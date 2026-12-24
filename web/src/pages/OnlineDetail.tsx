import { useEffect, useMemo, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Download, Folder, Play } from "lucide-react";
import { useOnlineMeta, useUserPreference } from "@/api/hooks";
import { useOnlineProgress, useOnlineStreams } from "@/api/hooks/online";
import { api } from "@/api/client";
import { queryKeys } from "@/api/queryKeys";
import type { ProgressTarget } from "@/components/online/useOnlineProgress";
import { clock, episodeLabel, firstEpisode, nextEpisode } from "@/components/online/episodes";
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
import { DownloadSheet } from "@/components/online/DownloadSheet";
import { DownloadProgress } from "@/components/online/DownloadProgress";
import { useAuthStore } from "@/store/auth";

interface Playing {
  id: string;
  title: string;
  episodeId?: string;
  startAt?: number;
  preferBinge?: string;
}

// Ficha de un título que viene de un add-on (/online/:type/:id).
export default function OnlineDetail() {
  const { t, i18n } = useTranslation();
  const { type = "", id = "" } = useParams();
  const { data, isLoading, error } = useOnlineMeta(type, id);
  const online = data?.title.source === "online";
  // Las fuentes se piden ya (de la película o del episodio que toca):
  // dicen qué idiomas hay y si hay algo que ver; el reproductor reutiliza
  // la misma lista. Con el id de la ficha: una relacionada llega como
  // "tmdb:N" y las fuentes solo entienden el de IMDb.
  const progress = useOnlineProgress(type, data?.title.id ?? "", online);
  const savedEp = progress.data?.episode_id;
  const nextEp =
    type === "series" && data && progress.isFetched
      ? (savedEp && data.episodes.some((e) => e.id === savedEp) ? savedEp : firstEpisode(data.episodes)?.id)
      : undefined;
  const streams = useOnlineStreams(
    type,
    type === "movie" ? (data?.title.id ?? id) : (nextEp ?? ""),
    online && (type === "movie" || !!nextEp),
  );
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
  // "Sin fuentes" solo si el add-on no tiene nada: si limita, no responde
  // o un filtro las quita todas, el reproductor dice por qué (y ofrece
  // otros idiomas).
  const noSources =
    streams.data?.found === 0 && streams.data.limited.length === 0 && streams.data.failed.length === 0;
  // Hay fuentes, pero ninguna en los idiomas elegidos en el servidor.
  const otherLangOnly = streams.data?.candidates.length === 0 && (streams.data.dropped.language ?? 0) > 0;

  const seasons = useMemo(() => {
    const set = new Set((data?.episodes ?? []).map((e) => e.season));
    // La temporada 0 son especiales: al final.
    return [...set].sort((a, b) => (a === 0 ? 1 : b === 0 ? -1 : a - b));
  }, [data]);
  const [season, setSeason] = useState<number | null>(null);
  const current = season ?? seasons[0] ?? null;
  // Lo que se está reproduciendo (peli o episodio), desde dónde y con qué
  // release seguir (siguiente episodio).
  const [playing, setPlaying] = useState<Playing | null>(null);
  const qc = useQueryClient();
  const [params, setParams] = useSearchParams();
  // Desde "Seguir viendo" (?play=1) arranca solo; luego se quita de la URL
  // para que "Atrás" no lo vuelva a lanzar.
  const [autoStarted, setAutoStarted] = useState(false);
  // Descargar a la biblioteca (admin): qué se elige y lo que va bajando.
  const isAdmin = useAuthStore((s) => s.user?.role === "admin");
  // Solo se bajan torrents: lo de una cuenta Xtream ("xt.") son enlaces.
  const canDownload = isAdmin && !id.startsWith("xt.");
  const [toDownload, setToDownload] = useState<{ id: string; label: string } | null>(null);
  const [jobIds, setJobIds] = useState<string[]>([]);
  useEffect(() => {
    if (!autoStarted || params.get("play") !== "1") return;
    const next = new URLSearchParams(params);
    next.delete("play");
    setParams(next, { replace: true });
  }, [autoStarted, params, setParams]);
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
  const saved = progress.data ?? null;

  // Película: reanudar si ya se empezó. Serie: el episodio que toca (o el
  // primero), reanudado si se quedó a medias.
  const target: Playing | null = (() => {
    if (!online) return null;
    if (title.type === "movie") {
      return { id: title.id, title: title.title, startAt: saved && saved.position >= 60 ? saved.position : undefined };
    }
    const ep = (saved?.episode_id && data.episodes.find((e) => e.id === saved.episode_id)) || firstEpisode(data.episodes);
    if (!ep) return null;
    const resume = saved?.episode_id === ep.id && saved.position >= 60 ? saved.position : undefined;
    return { id: ep.id, title: `${title.title} · ${episodeLabel(ep)}`, episodeId: ep.id, startAt: resume, preferBinge: saved?.binge_group };
  })();
  const playLabel = (() => {
    if (!target) return "";
    if (title.type === "movie") {
      return target.startAt
        ? t("online.resumeAt", { time: clock(target.startAt), defaultValue: `Reanudar · ${clock(target.startAt)}` })
        : t("online.play", { defaultValue: "Reproducir" });
    }
    const ep = data.episodes.find((e) => e.id === target.episodeId);
    const label = ep ? `T${ep.season} · E${ep.episode}` : "";
    return saved?.episode_id
      ? t("online.continueEp", { ep: label, defaultValue: `Continuar · ${label}` })
      : t("online.playEp", { ep: label, defaultValue: `Reproducir · ${label}` });
  })();
  if (params.get("play") === "1" && target && progress.isFetched && !playing && !autoStarted) {
    setAutoStarted(true);
    setPlaying(target);
  }

  const progressFor = (p: Playing): ProgressTarget => {
    const ep = p.episodeId ? data.episodes.find((e) => e.id === p.episodeId) : undefined;
    return {
      type: title.type === "series" ? "series" : "movie",
      title_id: title.id,
      episode_id: ep?.id,
      episode_label: ep ? episodeLabel(ep) : undefined,
      title: title.title,
      poster_url: title.poster_url,
      backdrop_url: title.backdrop_url,
    };
  };
  // Al acabar un episodio, el siguiente con la misma release; al acabar la
  // serie, fuera de "Seguir viendo".
  const onEnded = (p: Playing) => (binge?: string) => {
    if (title.type !== "series" || !p.episodeId) return;
    const nx = nextEpisode(data.episodes, p.episodeId);
    if (!nx) {
      void api.deleteOnlineProgress("series", title.id).catch(() => {});
      return;
    }
    const np: Playing = { id: nx.id, title: `${title.title} · ${episodeLabel(nx)}`, episodeId: nx.id, preferBinge: binge };
    void api.putOnlineProgress({ ...progressFor(np), position: 0, duration: 0, binge_group: binge }).catch(() => {});
    setPlaying(np);
  };
  const closePlayer = () => {
    setPlaying(null);
    void qc.invalidateQueries({ queryKey: queryKeys.onlineProgress(type, title.id) });
    void qc.invalidateQueries({ queryKey: queryKeys.onlineContinue });
  };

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
            {target && (
              <HeroPlayButton
                disabled={title.type === "movie" && noSources}
                onClick={() => setPlaying(target)}
                progress={saved && saved.duration > 0 && target.startAt ? (saved.position / saved.duration) * 100 : null}
                label={
                  title.type === "movie" && noSources
                    ? t("online.noSourcesShort", { defaultValue: "Sin fuentes" })
                    : playLabel
                }
              />
            )}
            {target?.startAt && !(title.type === "movie" && noSources) && (
              <button
                type="button"
                onClick={() => setPlaying({ ...target, startAt: undefined })}
                className="inline-flex h-12 items-center justify-center rounded-full px-5 text-sm font-medium text-white/80 ring-1 ring-white/20 transition-colors hover:bg-white/10 md:h-11"
              >
                {t("online.fromStart", { defaultValue: "Desde el principio" })}
              </button>
            )}
            {canDownload && target && (
              <button
                type="button"
                onClick={() => setToDownload({ id: target.id, label: target.title })}
                aria-label={t("online.downloadToLibrary")}
                title={t("online.downloadToLibrary")}
                className="inline-flex size-12 items-center justify-center rounded-full text-white/80 ring-1 ring-white/20 transition-colors hover:bg-white/10 md:size-11"
              >
                <Download className="size-5" aria-hidden />
              </button>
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
          online && otherLangOnly ? (
            // De Tendencias y demás filas salen títulos sin fuente en tu
            // idioma: se avisa antes de darle a reproducir.
            <p className="text-center text-sm text-white/70 md:text-left">
              {t("online.onlyOtherLanguages", { count: streams.data?.dropped.language })}
            </p>
          ) : (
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
        <DownloadProgress ids={jobIds} />
        {online && (streams.data?.dropped.no_disk ?? 0) > 0 && (
          // Se ocultaban sin decirlo (70 de una película).
          <p className="text-xs text-amber-300">{t("online.hiddenNoDisk", { count: streams.data?.dropped.no_disk })}</p>
        )}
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
                    onClick={() =>
                      setPlaying({
                        id: e.id,
                        title: `${title.title} · ${episodeLabel(e)}`,
                        episodeId: e.id,
                        startAt: saved?.episode_id === e.id && saved.position >= 60 ? saved.position : undefined,
                        preferBinge: saved?.binge_group,
                      })
                    }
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
                  <div className="min-w-0 flex-1">
                    <p className="text-sm font-medium text-text-primary">
                      {e.episode}. {e.title}
                    </p>
                    {e.overview && <p className="mt-1 line-clamp-3 text-xs text-text-muted">{e.overview}</p>}
                  </div>
                  {canDownload && title.source === "online" && (
                    <button
                      type="button"
                      onClick={() => setToDownload({ id: e.id, label: `${title.title} · ${episodeLabel(e)}` })}
                      aria-label={t("online.downloadEpisode", { n: e.episode })}
                      className="flex size-9 shrink-0 items-center justify-center self-center rounded-full text-text-muted hover:bg-white/10 hover:text-text-primary"
                    >
                      <Download className="size-4" aria-hidden />
                    </button>
                  )}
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
              className="-mx-6 sm:-mx-3"
              innerClassName="flex w-max gap-4 px-6 sm:px-3"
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
      {toDownload && (
        <DownloadSheet
          open
          type={title.type}
          id={toDownload.id}
          label={toDownload.label}
          onClose={() => setToDownload(null)}
          onStarted={(job) => setJobIds((ids) => (ids.includes(job) ? ids : [...ids, job]))}
        />
      )}
      {playing && (
        <OnlinePlayer
          key={playing.id}
          type={title.type}
          id={playing.id}
          title={playing.title}
          lang={audioLang}
          startAt={playing.startAt}
          preferBinge={playing.preferBinge}
          progress={progressFor(playing)}
          onEnded={onEnded(playing)}
          onClose={closePlayer}
        />
      )}
    </div>
  );
}
