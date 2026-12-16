import { useMemo, useState } from "react";
import { Link, useParams } from "react-router";
import { useTranslation } from "react-i18next";
import { Folder, Play, Star } from "lucide-react";
import { useOnlineMeta } from "@/api/hooks";
import { useOnlineStreams } from "@/api/hooks/online";
import { EmptyState, Skeleton } from "@/components/common";
import { GlassSelect } from "@/components/common/GlassSelect";
import { OnlinePlayer, SourceBadge, TitleLogo, onlineHref } from "@/components/online";
import { sourceLanguages, useAudioLang } from "@/components/online/audioLang";
import { languageLabel } from "@/components/player/audioTracks";
import { normaliseLanguage } from "@/utils/playbackPrefs";

// Ficha de un título que viene de un add-on (/online/:type/:id).
export default function OnlineDetail() {
  const { t, i18n } = useTranslation();
  const { type = "", id = "" } = useParams();
  const { data, isLoading, error } = useOnlineMeta(type, id);
  const online = data?.title.source === "online";
  // Las fuentes de la película se piden ya: dicen qué idiomas hay y si
  // hay algo que ver; el reproductor reutiliza la misma lista.
  const streams = useOnlineStreams(type, id, online && type === "movie");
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
  const facts = [title.year, data.runtime, ...(data.genres ?? []).slice(0, 3)].filter(Boolean);
  const episodes = data.episodes.filter((e) => e.season === current);

  return (
    <div className="-mx-4 -mb-4 flex min-h-viewport flex-col bg-bg-base md:-mx-6 md:-mb-6">
      <section
        className="relative isolate flex min-h-[60vh] items-end overflow-hidden px-4 pb-8 md:px-12"
        style={{ marginTop: "calc(var(--topbar-height) * -1)", paddingTop: "calc(var(--topbar-height) + 1.5rem)" }}
      >
        {title.backdrop_url && (
          <img src={title.backdrop_url} alt="" className="absolute inset-0 -z-10 size-full object-cover" />
        )}
        <div className="absolute inset-0 -z-10 bg-gradient-to-t from-bg-base via-bg-base/70 to-transparent" />
        <div className="flex w-full max-w-5xl items-end gap-6">
          {title.poster_url && (
            <img
              src={title.poster_url}
              alt=""
              className="hidden w-44 shrink-0 rounded-(--radius-lg) shadow-2xl ring-1 ring-white/10 md:block"
            />
          )}
          <div className="flex min-w-0 flex-col gap-3">
            <SourceBadge source={title.source} className="self-start" />
            <TitleLogo key={data.logo_url} logoUrl={data.logo_url} title={title.title} />
            <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-white/70">
              {title.rating && (
                <span className="inline-flex items-center gap-1 text-white">
                  <Star className="size-3.5 text-warning" fill="currentColor" aria-hidden />
                  {title.rating}
                </span>
              )}
              {facts.map((f) => (
                <span key={String(f)}>{f}</span>
              ))}
            </p>
            {title.overview && <p className="max-w-2xl text-sm leading-relaxed text-white/80 md:text-base">{title.overview}</p>}
            <div className="mt-1 flex flex-wrap gap-3">
              {/* Local primero: si está en tu biblioteca no se buscan fuentes. */}
              {online && title.type === "movie" && (
                <button
                  type="button"
                  disabled={noSources}
                  onClick={() => setPlaying({ id: title.id, title: title.title })}
                  className="inline-flex items-center gap-2 rounded-full bg-white px-5 py-2.5 text-sm font-semibold text-black transition-colors hover:bg-white/85 disabled:cursor-default disabled:bg-white/30 disabled:text-white/70"
                >
                  <Play className="size-4" fill="currentColor" aria-hidden />
                  {noSources
                    ? t("online.noSourcesShort", { defaultValue: "Sin fuentes" })
                    : t("online.play", { defaultValue: "Reproducir" })}
                </button>
              )}
              {online && !noSources && langOptions.length > 0 && (
                <GlassSelect
                  value={audioLang}
                  onChange={setLang}
                  label={t("online.audioLanguage", { defaultValue: "Idioma del audio" })}
                  options={langOptions}
                />
              )}
              {title.source === "local" && (
                <Link
                  to={onlineHref(title)}
                  className="inline-flex items-center gap-2 rounded-full bg-white px-5 py-2.5 text-sm font-semibold text-black transition-colors hover:bg-white/85"
                >
                  <Folder className="size-4" aria-hidden />
                  {t("online.openLocal", { defaultValue: "Ver en tu biblioteca" })}
                </Link>
              )}
            </div>
          </div>
        </div>
      </section>

      <div className="flex max-w-5xl flex-col gap-8 px-4 pb-12 md:px-12">
        {((data.cast?.length ?? 0) > 0 || (data.director?.length ?? 0) > 0) && (
          <dl className="grid gap-2 text-sm sm:grid-cols-[auto_1fr] sm:gap-x-6">
            {(data.director?.length ?? 0) > 0 && (
              <>
                <dt className="text-text-muted">{t("online.director", { defaultValue: "Dirección" })}</dt>
                <dd className="text-text-primary">{data.director?.join(", ")}</dd>
              </>
            )}
            {(data.cast?.length ?? 0) > 0 && (
              <>
                <dt className="text-text-muted">{t("online.cast", { defaultValue: "Reparto" })}</dt>
                <dd className="text-text-primary">{data.cast?.slice(0, 8).join(", ")}</dd>
              </>
            )}
          </dl>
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
