import { useMemo, useState } from "react";
import { Link, useParams } from "react-router";
import { useTranslation } from "react-i18next";
import { Folder, Play } from "lucide-react";
import { useOnlineMeta, useUserPreference } from "@/api/hooks";
import { useOnlineStreams } from "@/api/hooks/online";
import { EmptyState, HorizontalScroller, Skeleton } from "@/components/common";
import { CastChip } from "@/components/media/CastChip";
import { GlassSelect } from "@/components/common/GlassSelect";
import { OnlineCard, OnlinePlayer, SourceBadge, TitleLogo, onlineHref } from "@/components/online";
import { sourceLanguages, useAudioLang } from "@/components/online/audioLang";
import { languageLabel } from "@/components/player/audioTracks";
import { DetailHero, HeroPlayButton } from "@/components/media/DetailHero";
import { HeroFacts } from "@/components/media/HeroFacts";
import { HeroTrailer } from "@/components/media/HeroTrailer";
import { OverviewWithReadMore } from "@/components/media/heroMeta";
import { useVibrantColors } from "@/hooks/useVibrantColors";
import { normaliseLanguage, TRAILERS_ENABLED_PREF_KEY } from "@/utils/playbackPrefs";
import { buildAuroraStyle } from "./itemDetail/aurora";

// Ficha de un título que viene de un add-on (/online/:type/:id).
export default function OnlineDetail() {
  const { t, i18n } = useTranslation();
  const { type = "", id = "" } = useParams();
  const { data, isLoading, error } = useOnlineMeta(type, id);
  const online = data?.title.source === "online";
  // Las fuentes de la película se piden ya: dicen qué idiomas hay y si
  // hay algo que ver; el reproductor reutiliza la misma lista.
  // Con el id de la ficha: una relacionada llega como "tmdb:N" y las
  // fuentes solo entienden el de IMDb.
  const streams = useOnlineStreams(type, data?.title.id ?? id, online && type === "movie");
  const appLang = normaliseLanguage(useAudioLang());
  const [langSel, setLang] = useState<string | null>(null);
  // Solo los idiomas que citan las fuentes: ofrecer "Español" sin ninguna
  // fuente en castellano hacía creer que sonaría en castellano.
  const cited = useMemo(() => sourceLanguages(streams.data?.candidates ?? []), [streams.data]);
  const audioLang =
    langSel ?? (cited.length === 0 || cited.includes(appLang) ? appLang : cited.includes("eng") ? "eng" : cited[0]);
  const langOptions = useMemo(() => {
    const locale = i18n.language?.startsWith("en") ? "en" : "es";
    return cited.map((c) => ({ value: c, label: languageLabel(c, locale) }));
  }, [cited, i18n.language]);
  // Con un add-on limitando, vacía no es "sin fuentes": el reproductor lo dice.
  const noSources = streams.data?.candidates.length === 0 && streams.data.limited.length === 0;

  const seasons = useMemo(() => {
    const set = new Set((data?.episodes ?? []).map((e) => e.season));
    // La temporada 0 son especiales: al final.
    return [...set].sort((a, b) => (a === 0 ? 1 : b === 0 ? -1 : a - b));
  }, [data]);
  const [season, setSeason] = useState<number | null>(null);
  const current = season ?? seasons[0] ?? null;
  // { id, title } de lo que se está reproduciendo (peli o episodio).
  const [playing, setPlaying] = useState<{ id: string; title: string } | null>(null);
  // Como en la ficha local: el tráiler sustituye al fondo al empezar.
  const [trailerActive, setTrailerActive] = useState(false);
  const [trailersEnabled] = useUserPreference<boolean>(TRAILERS_ENABLED_PREF_KEY, true);
  const palette = useVibrantColors(data?.title.backdrop_url ?? data?.title.poster_url ?? null);

  if (isLoading) {
    return (
      <div className="flex flex-col gap-4 py-8">
        <Skeleton variant="rectangular" className="h-[40vh] w-full rounded-xl" />
        <Skeleton variant="text" width="40%" />
      </div>
    );
  }
  if (error || !data) {
    return (
      <EmptyState
        title={t("online.notFound", { defaultValue: "No se pudo cargar este título" })}
        description={error?.message}
      />
    );
  }

  const title = data.title;
  const episodes = data.episodes.filter((e) => e.season === current);

  // Mismo color de fondo que la ficha local, sacado del fondo (que
  // llega por /addons/image, del mismo origen: se puede leer).
  const { detailStyle, auroraBackground } = buildAuroraStyle({
    vibrant: palette.vibrant ?? undefined,
    muted: palette.muted ?? undefined,
    darkVibrant: palette.darkVibrant ?? undefined,
    lightVibrant: palette.lightVibrant ?? undefined,
    lightMuted: palette.lightMuted ?? undefined,
  });
  const rating = title.rating ? Number.parseFloat(title.rating) : null;

  return (
    <div
      className="-mx-4 -mb-4 flex min-h-viewport flex-col md:-mx-6 md:-mb-6"
      style={auroraBackground ? { ...detailStyle, ...auroraBackground } : detailStyle}
    >
      <DetailHero
        backdropUrl={title.backdrop_url ?? title.poster_url ?? null}
        posterUrl={title.poster_url ?? null}
        posterAlt={title.title}
        backdropHidden={trailerActive}
        trailer={
          data.trailer && (
            <HeroTrailer
              siteKey={data.trailer.site}
              videoKey={data.trailer.key}
              userOptedOut={!trailersEnabled}
              onReveal={() => setTrailerActive(true)}
              onDismiss={() => setTrailerActive(false)}
            />
          )
        }
        title={
          <>
            <SourceBadge source={title.source} />
            <TitleLogo key={data.logo_url} logoUrl={data.logo_url} title={title.title} />
          </>
        }
        facts={
          <HeroFacts
            date={title.year ? String(title.year) : null}
            duration={data.runtime ?? null}
            rating={rating != null && Number.isFinite(rating) ? rating : null}
            genres={(data.genres ?? []).slice(0, 3)}
          />
        }
        actions={
          <>
            {/* Local primero: si está en tu biblioteca no se buscan fuentes. */}
            {online && title.type === "movie" && (
              <HeroPlayButton
                disabled={noSources}
                onClick={() => setPlaying({ id: title.id, title: title.title })}
                label={
                  noSources
                    ? t("online.noSourcesShort", { defaultValue: "Sin fuentes" })
                    : t("online.play", { defaultValue: "Reproducir" })
                }
              />
            )}
            {title.source === "local" && (
              <Link
                to={onlineHref(title)}
                className="inline-flex h-12 flex-1 items-center justify-center gap-2 rounded-full bg-white px-7 text-[15px] font-semibold text-black transition-colors hover:bg-white/85 md:h-11 md:flex-none"
              >
                <Folder className="size-4" aria-hidden />
                {t("online.openLocal", { defaultValue: "Ver en tu biblioteca" })}
              </Link>
            )}
          </>
        }
        pickers={
          online &&
          !noSources &&
          langOptions.length > 0 && (
            <div className="flex justify-center md:justify-start">
              <GlassSelect
                value={audioLang}
                onChange={setLang}
                label={t("online.audioLanguage", { defaultValue: "Idioma del audio" })}
                options={langOptions}
              />
            </div>
          )
        }
        body={
          <>
            <OverviewWithReadMore overview={title.overview} />
            {(data.director?.length ?? 0) > 0 && (
              <p className="text-sm text-white/85">
                {t("itemDetail.directedBy", { name: data.director?.join(", ") })}
              </p>
            )}
            {(data.people?.length ?? 0) === 0 && (data.cast?.length ?? 0) > 0 && (
              <p className="text-sm text-white/70">
                <span className="text-white/50">{t("online.cast", { defaultValue: "Reparto" })}:</span>{" "}
                {data.cast?.slice(0, 6).join(", ")}
              </p>
            )}
          </>
        }
      />

      <div className="flex max-w-5xl flex-col gap-8 px-6 pb-12 sm:px-10 lg:px-16">
        {(data.people?.length ?? 0) > 0 && (
          <section>
            <h2 className="mb-3 text-lg font-semibold text-text-primary">{t("itemDetail.cast")}</h2>
            <HorizontalScroller
              ariaLabel={t("itemDetail.cast")}
              className="-mx-6 sm:mx-0"
              innerClassName="flex w-max gap-3 px-6 sm:px-0"
              paddingClassName="py-2"
            >
              {data.people?.map((p, i) => (
                <CastChip
                  key={`${p.name}-${i}`}
                  linked={false}
                  person={{ id: p.name, name: p.name, role: "actor", character: p.character, image_url: p.photo_url, sort_order: i }}
                />
              ))}
            </HorizontalScroller>
          </section>
        )}

        {current != null && (
          <section className="flex flex-col gap-4">
            <div className="flex items-center justify-between gap-3">
              <h2 className="text-lg font-semibold text-white">{t("online.episodes", { defaultValue: "Episodios" })}</h2>
              {seasons.length > 1 && (
                <GlassSelect
                  value={String(current)}
                  onChange={(v) => setSeason(Number(v))}
                  label={t("online.season", { defaultValue: "Temporada" })}
                  options={seasons.map((s) => ({
                    value: String(s),
                    label:
                      s === 0
                        ? t("online.specials", { defaultValue: "Especiales" })
                        : t("online.seasonN", { n: s, defaultValue: `Temporada ${s}` }),
                  }))}
                />
              )}
            </div>
            <ol className="flex flex-col gap-3">
              {episodes.map((e) => (
                <li key={e.id} className="flex gap-4">
                  <button
                    type="button"
                    disabled={title.source === "local"}
                    onClick={() => setPlaying({ id: e.id, title: `${title.title} · ${e.season}x${e.episode} ${e.title}` })}
                    aria-label={t("online.playEpisode", { n: e.episode, defaultValue: `Reproducir episodio ${e.episode}` })}
                    className="group relative aspect-video w-36 shrink-0 overflow-hidden rounded-(--radius-md) bg-bg-elevated disabled:cursor-default sm:w-48"
                  >
                    {e.thumb_url && <img src={e.thumb_url} alt="" loading="lazy" className="size-full object-cover" />}
                    {title.source === "online" && (
                      <span className="absolute inset-0 flex items-center justify-center bg-black/0 transition-colors group-hover:bg-black/40">
                        <Play className="size-7 text-white opacity-80 drop-shadow group-hover:opacity-100" fill="currentColor" aria-hidden />
                      </span>
                    )}
                  </button>
                  <div className="min-w-0">
                    <p className="text-sm font-medium text-text-primary">
                      {e.episode}. {e.title}
                    </p>
                    {e.overview && <p className="mt-1 line-clamp-3 text-xs text-text-muted">{e.overview}</p>}
                  </div>
                </li>
              ))}
            </ol>
          </section>
        )}
        {(data.related?.length ?? 0) > 0 && (
          <section>
            <h2 className="mb-3 text-lg font-semibold text-text-primary">{t("itemDetail.recommendations")}</h2>
            <HorizontalScroller
              ariaLabel={t("itemDetail.recommendations")}
              className="-mx-6 sm:mx-0"
              innerClassName="flex w-max gap-4 px-6 sm:px-0"
              paddingClassName="py-2"
            >
              {data.related?.map((r) => (
                <div key={`${r.type}:${r.id}`} className="w-[140px] shrink-0">
                  <OnlineCard title={r} />
                </div>
              ))}
            </HorizontalScroller>
          </section>
        )}
      </div>
      {playing && (
        <OnlinePlayer
          key={playing.id}
          type={title.type}
          id={playing.id}
          title={playing.title}
          lang={audioLang}
          onClose={() => setPlaying(null)}
        />
      )}
    </div>
  );
}
