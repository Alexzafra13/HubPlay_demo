import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import Hls from "hls.js";
import { SkipForward, X } from "lucide-react";
import { api } from "@/api/client";
import { ApiError } from "@/api/types";
import { useOnlineStreams } from "@/api/hooks/online";
import { queryKeys } from "@/api/queryKeys";
import { NoSources } from "./NoSources";
import { useAuthStore } from "@/store/auth";
import { usePlayerStore } from "@/store/player";
import { useControlsVisibility } from "@/hooks/useControlsVisibility";
import { useFullscreenSync } from "@/hooks/useFullscreenSync";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePlayerActions } from "@/hooks/usePlayerActions";
import { usePlayerKeyboard } from "@/hooks/usePlayerKeyboard";
import { useTapSeekGestures } from "@/hooks/useTapSeekGestures";
import { useVideoElementSync } from "@/hooks/useVideoElementSync";
import { useVideoPlaybackEvents } from "@/hooks/useVideoPlaybackEvents";
import { PlayerControls } from "@/components/player/PlayerControls";
import { buildPickerTracksFromDB, languageLabel, type AudioTrack } from "@/components/player/audioTracks";
import { PLAYER_GLASS } from "@/components/player/playerGlass";
import { normaliseLanguage } from "@/utils/playbackPrefs";
import { sortByLanguage, useAudioLang } from "./audioLang";
import type { AddonPlay, OnlineProgress } from "@/api/types";

// Sin datos en este tiempo, la fuente se da por muerta y se pasa a la
// siguiente: mejor que dejar al usuario mirando un spinner.
export const STALL_MS = 20_000;
// Un torrent baja las primeras piezas de pares lentos: más margen.
export const TORRENT_STALL_MS = 60_000;

type Phase =
  | { kind: "loading" }
  | { kind: "none" } // ningún add-on dio fuentes
  // audio: pista pedida a mano (sin ella, la del idioma de la app).
  // start: verla desde ese segundo (salto a lo aún sin convertir).
  // force: convertir aunque el servidor (sin GPU) no lo haga de oficio.
  // why: por qué se pide (va al log del servidor): caida, error, atasco,
  // manual, salto, audio.
  | { kind: "trying"; idx: number; play?: AddonPlay; audio?: number; start?: number; force?: boolean; why?: string }
  | { kind: "exhausted" }
  // El servidor tiene lleno el cupo de torrents: no es la fuente, no se
  // prueban más (fallaban todas, una tras otra).
  | { kind: "busy"; idx: number };

// La pista del idioma pedido; si no está, la inglesa (como el servidor).
function pickByLanguage(tracks: { lang: string }[], lang: string): number {
  for (const want of [normaliseLanguage(lang), "eng"]) {
    const i = tracks.findIndex((t) => want !== "" && normaliseLanguage(t.lang) === want);
    if (i >= 0) return i;
  }
  return -1;
}

/** Lo que se guarda en "Seguir viendo" (la posición la pone el reproductor). */
export type ProgressTarget = Omit<OnlineProgress, "position" | "duration" | "binge_group" | "updated_at">;

// Cada cuánto se guarda por dónde va (y al pausar y al cerrar).
const SAVE_EVERY_MS = 15_000;

export function OnlinePlayer({
  type,
  id,
  title,
  lang: langProp,
  onClose,
  startAt,
  preferBinge,
  progress,
  onEnded,
}: {
  type: string;
  /** Id de la película o del episodio ("tt0903747:1:1"). */
  id: string;
  title: string;
  /** Idioma de audio elegido en la ficha (ISO 639). */
  lang?: string;
  onClose: () => void;
  /** Reanudar: empezar en este segundo. */
  startAt?: number;
  /** La release que se vio en el episodio anterior: se prueba antes. */
  preferBinge?: string;
  /** Con él se guarda por dónde va ("Seguir viendo"). */
  progress?: ProgressTarget;
  /** Al acabar, con la release que sonaba (siguiente episodio). */
  onEnded?: (bingeGroup?: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const isAdmin = useAuthStore((s) => s.user?.role === "admin");
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const hlsRef = useRef<Hls | null>(null);
  const [phaseState, setPhase] = useState<Phase>({ kind: "loading" });
  const [hlsAudio, setHlsAudio] = useState<{ tracks: AudioTrack[]; current: number }>({ tracks: [], current: -1 });

  // El audio elegido en la ficha; si no, el de Ajustes o el de la app.
  const appLang = useAudioLang();
  const lang = langProp || appLang;
  const locale: "es" | "en" = i18n.language?.startsWith("en") ? "en" : "es";

  // El orden se fija con el idioma al abrir: cambiarlo después no mueve
  // la fuente que suena.
  const [orderLang] = useState(lang);
  // "Ver en otros idiomas": sin el filtro de idiomas del servidor, también
  // al prepararla (no mira sus pistas).
  const [anyLang, setAnyLang] = useState(false);
  const qc = useQueryClient();
  const streams = useOnlineStreams(type, id, true, anyLang);
  const candidates = useMemo(() => {
    const byLang = sortByLanguage(streams.data?.candidates ?? [], orderLang);
    // Siguiente episodio: primero la misma release (mismo idioma y calidad).
    if (!preferBinge) return byLang;
    return [...byLang].sort((a, b) => Number(b.binge_group === preferBinge) - Number(a.binge_group === preferBinge));
  }, [streams.data, orderLang, preferBinge]);
  const limited = streams.data?.limited ?? [];
  // Mientras carga, la fase sale de la lista: la primera fuente o ninguna.
  let phase = phaseState;
  if (phase.kind === "loading" && streams.isError) phase = { kind: "none" };
  else if (phase.kind === "loading" && streams.data)
    phase = candidates.length > 0 ? { kind: "trying", idx: 0, start: startAt && startAt > 1 ? startAt : undefined } : { kind: "none" };

  // Fuentes que el servidor (sin GPU) solo convierte si se pide: se
  // ofrecen al final. Ref para que next no cambie (y no reenganche el
  // vídeo) cada vez que se apunta una.
  const [heavy, setHeavy] = useState<string[]>([]);
  // Por qué se saltó la fuente anterior (sin pares, otro idioma): sin
  // esto parecía que la web no hacía nada durante 20 s.
  const [skipNote, setSkipNote] = useState<string | null>(null);
  // Alguna resultó no tener los idiomas elegidos: si no queda ninguna, se
  // ofrece verla en otro idioma en vez de dejarlo en nada.
  const [wrongLangSeen, setWrongLangSeen] = useState(false);
  // Sin ninguna en los idiomas elegidos que funcione, se pasa sola a las de
  // otros idiomas: con un botón se pulsaba "Reintentar" y se volvía a
  // probar la misma fuente muerta. Lo que suena lo dice el aviso de arriba.
  const [autoOther, setAutoOther] = useState(false);
  const otherLeft = (streams.data?.dropped.language ?? 0) > 0 || wrongLangSeen;
  if (!anyLang && otherLeft && (phase.kind === "none" || phase.kind === "exhausted")) {
    setAnyLang(true);
    setAutoOther(true);
    setPhase({ kind: "loading" });
  }
  const heavyRef = useRef<string[]>([]);

  // Pasa a la siguiente fuente (o se acaba la lista). at: el punto de la
  // película por el que iba, para seguir ahí y no volver al principio.
  // force: solo entre las que hay que convertir a mano.
  const next = useCallback(
    (from: number, at?: number, force?: boolean, why?: string) => {
      let i = from + 1;
      if (force) while (i < candidates.length && !heavyRef.current.includes(candidates[i].key)) i++;
      setPhase(
        i < candidates.length
          ? { kind: "trying", idx: i, start: at && at > 1 ? at : undefined, force, why }
          : { kind: "exhausted" },
      );
    },
    [candidates],
  );

  const langRef = useRef(lang);
  useEffect(() => {
    langRef.current = lang;
  }, [lang]);

  const idx = phase.kind === "trying" ? phase.idx : -1;
  const play = phase.kind === "trying" ? phase.play : undefined;
  const audioReq = phase.kind === "trying" ? phase.audio : undefined;
  const startReq = phase.kind === "trying" ? phase.start : undefined;
  const forceReq = phase.kind === "trying" ? phase.force : undefined;
  const whyReq = phase.kind === "trying" ? phase.why : undefined;

  // 1) Preguntar al servidor cómo se reproduce la fuente actual.
  useEffect(() => {
    if (idx < 0 || play) return;
    let cancelled = false;
    // El idioma por ref: al llegar los ajustes cambia y volvía a pedir la
    // misma fuente (que ya estaba en camino).
    const opts: { lang: string; audio?: number; start?: number; reencode?: 1; why?: string; any_lang?: 1 } = {
      lang: langRef.current,
    };
    if (whyReq) opts.why = whyReq;
    if (anyLang) opts.any_lang = 1;
    if (audioReq !== undefined) opts.audio = audioReq;
    if (startReq) opts.start = startReq;
    if (forceReq) opts.reencode = 1;
    const { key, torrent } = candidates[idx];
    api
      .addonPlay(key, opts, torrent)
      .then(
        (p) =>
          !cancelled && setPhase({ kind: "trying", idx, play: p, audio: audioReq, start: startReq, force: forceReq, why: whyReq }),
      )
      .catch((e: unknown) => {
        if (cancelled) return;
        if (e instanceof ApiError && e.code === "TORRENTS_BUSY") {
          setPhase({ kind: "busy", idx });
          return;
        }
        if (e instanceof ApiError && e.code === "NEEDS_TRANSCODE" && !heavyRef.current.includes(key)) {
          heavyRef.current = [...heavyRef.current, key];
          setHeavy(heavyRef.current);
        }
        const wrongLang = e instanceof ApiError && e.code === "WRONG_LANGUAGE";
        if (wrongLang) {
          setSkipNote(t("online.skippedLang", { detail: e.message }));
          setWrongLangSeen(true);
          // El servidor ya no la ofrece; la lista guardada sí: al volver a
          // abrir se pide otra (sin cambiar la que se está probando).
          void qc.invalidateQueries({ queryKey: queryKeys.onlineStreams(type, id), refetchType: "none" });
        }
        else if (e instanceof ApiError && /sin pares/.test(e.message)) setSkipNote(t("online.skippedNoPeers"));
        else setSkipNote(null);
        // Sin los idiomas que quiere el servidor: el log lo dice aparte.
        next(idx, startReq, forceReq, wrongLang ? "idioma" : "caida");
      });
    return () => {
      cancelled = true;
    };
  }, [idx, play, audioReq, startReq, forceReq, whyReq, candidates, next, t, anyLang, qc, type, id]);

  // 2) Engancharla al <video>; cualquier fallo o un atasco → la siguiente.
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !play) return;
    let hls: Hls | null = null;
    // Con conversión el servidor ya empieza en play.start; si no (directo
    // o lista del add-on), el salto lo hace el reproductor.
    // De corrido no se puede empezar en otro punto: desde el principio.
    const resume = play.start === undefined && !play.sequential ? (startReq ?? 0) : 0;
    const failWhy = (why: string) => () => next(idx, (play.start ?? 0) + video.currentTime || startReq, forceReq, why);
    const fail = failWhy("error");
    const stallMs = candidates[idx]?.torrent ? TORRENT_STALL_MS : STALL_MS;
    const stall = window.setTimeout(failWhy("atasco"), stallMs);
    // Lo mismo a mitad: si se queda esperando datos y no llegan, otra
    // fuente. En pausa no espera nada.
    let midStall: number | undefined;
    const onWaiting = () => {
      window.clearTimeout(midStall);
      midStall = window.setTimeout(failWhy("atasco"), stallMs);
    };
    const onMoving = () => window.clearTimeout(midStall);
    video.addEventListener("waiting", onWaiting);
    video.addEventListener("playing", onMoving);
    video.addEventListener("timeupdate", onMoving);
    video.addEventListener("pause", onMoving);
    const ok = () => {
      window.clearTimeout(stall);
      setSkipNote(null);
    };
    const seekResume = () => {
      if (resume > 0) video.currentTime = resume;
    };
    video.addEventListener("loadeddata", ok);
    // Una conversión del servidor (no la lista del add-on) se para en
    // cuanto se deja de ver: al cerrar, cambiar de fuente o de página, y
    // al cerrar la pestaña o la app (pagehide). Si no, ffmpeg seguía 5 min
    // bajando y escribiendo.
    // Un torrent en directo no se convierte, pero ocupa sitio en el cupo.
    const direct = play.mode === "direct" && candidates[idx]?.torrent ? candidates[idx].key : undefined;
    const session = /^\/api\/v1\/addons\/hls\/([^/]+)\//.exec(play.url)?.[1] ?? direct;
    let stopped = false;
    const stopSession = () => {
      if (!session || stopped) return;
      stopped = true;
      void api.addonStop(session).catch(() => {});
    };
    window.addEventListener("pagehide", stopSession);
    // hls.js antes que el HLS nativo (como useHls): el de Chrome no aguanta
    // la lista que crece mientras ffmpeg convierte y corta la reproducción.
    if (play.mode === "hls" && Hls.isSupported()) {
      const h = new Hls({
        // La lista es EVENT: sin esto hls.js la trata como directo y
        // empieza cerca del final de lo convertido, no al principio.
        startPosition: resume,
        backBufferLength: 90,
        // ffmpeg arranca en frío: el primer byte de un segmento tarda.
        fragLoadPolicy: {
          default: {
            maxTimeToFirstByteMs: 30000,
            maxLoadTimeMs: 120000,
            timeoutRetry: { maxNumRetry: 4, retryDelayMs: 1000, maxRetryDelayMs: 8000 },
            errorRetry: { maxNumRetry: 6, retryDelayMs: 1000, maxRetryDelayMs: 8000 },
          },
        },
      });
      let recovered = false;
      h.on(Hls.Events.ERROR, (_e, data) => {
        // Salto atrás a algo que el servidor borró por falta de disco: la
        // misma fuente, convertida otra vez desde ahí.
        if (data.response?.code === 410) {
          setPhase({
            kind: "trying", idx, audio: audioReq, start: (play.start ?? 0) + video.currentTime, force: forceReq, why: "salto",
          });
          return;
        }
        if (!data.fatal) return;
        // Un error de medio suele arreglarse reenganchando; una vez.
        if (data.type === Hls.ErrorTypes.MEDIA_ERROR && !recovered) {
          recovered = true;
          h.recoverMediaError();
          return;
        }
        fail();
      });
      // Listas .m3u8 de add-ons con varias pistas de audio (EXT-X-MEDIA).
      h.on(Hls.Events.MANIFEST_PARSED, () => {
        const tracks = h.audioTracks.map((a, i) => ({ id: i, name: a.name || a.lang || `Audio ${i + 1}`, lang: a.lang ?? "" }));
        if (tracks.length < 2) return;
        const pick = pickByLanguage(tracks, langRef.current);
        if (pick >= 0) h.audioTrack = pick;
        setHlsAudio({ tracks, current: pick >= 0 ? pick : h.audioTrack });
      });
      h.loadSource(play.url);
      h.attachMedia(video);
      hls = h;
      hlsRef.current = h;
    } else {
      // Sin hls.js, el error del <video> es la única señal de fallo.
      video.addEventListener("error", fail);
      video.addEventListener("loadedmetadata", seekResume, { once: true });
      video.src = play.url;
    }
    void video.play().catch(() => {}); // el autoplay puede pedir un toque
    return () => {
      window.clearTimeout(stall);
      window.clearTimeout(midStall);
      video.removeEventListener("waiting", onWaiting);
      video.removeEventListener("playing", onMoving);
      video.removeEventListener("timeupdate", onMoving);
      video.removeEventListener("pause", onMoving);
      video.removeEventListener("loadeddata", ok);
      video.removeEventListener("error", fail);
      video.removeEventListener("loadedmetadata", seekResume);
      hls?.destroy();
      hlsRef.current = null;
      setHlsAudio({ tracks: [], current: -1 });
      video.removeAttribute("src");
      video.load();
      window.removeEventListener("pagehide", stopSession);
      stopSession();
    };
  }, [play, idx, next, startReq, forceReq, audioReq, candidates]);

  const current = idx >= 0 ? candidates[idx] : undefined;
  const onEndedRef = useRef(onEnded);
  useEffect(() => {
    onEndedRef.current = onEnded;
  }, [onEnded]);

  // ─── Controles: los mismos que el reproductor local ────────────────────
  const volume = usePlayerStore((s) => s.volume);
  const isMuted = usePlayerStore((s) => s.isMuted);
  const isFullscreen = usePlayerStore((s) => s.isFullscreen);
  const setVolume = usePlayerStore((s) => s.setVolume);
  const toggleMute = usePlayerStore((s) => s.toggleMute);
  const setFullscreen = usePlayerStore((s) => s.setFullscreen);
  const [playbackRate, setPlaybackRate] = useState(1);

  const controlsRef = useRef({ showControls: () => {}, keepControlsVisible: () => {} });
  const { isPlaying, currentTime, duration, buffered } = useVideoPlaybackEvents({
    videoRef,
    itemId: current?.key ?? "",
    knownDuration: play?.duration,
    onActivity: () => controlsRef.current.showControls(),
    onSettled: () => controlsRef.current.keepControlsVisible(),
    markPlayedOnEnd: false,
  });
  const { controlsVisible, showControls, hideControls, handleMouseMove, handleMouseLeave, keepControlsVisible } =
    useControlsVisibility(isPlaying);
  useEffect(() => {
    controlsRef.current.showControls = showControls;
    controlsRef.current.keepControlsVisible = keepControlsVisible;
  }, [showControls, keepControlsVisible]);

  const isMobile = useIsMobile();
  const {
    togglePlayPause,
    handleSurfaceTap,
    handleSeek,
    handleVolumeChange,
    handleToggleMute,
    handleToggleFullscreen,
    handleClose,
  } = usePlayerActions({
    videoRef,
    containerRef,
    isMobile,
    controlsVisible,
    showControls,
    hideControls,
    isMuted,
    setVolume,
    toggleMute,
    onClose,
  });
  useVideoElementSync({ videoRef, volume, isMuted, playbackRate, sourceKey: play?.url ?? null });
  useFullscreenSync(setFullscreen);
  usePlayerKeyboard({
    videoRef,
    onTogglePlay: togglePlayPause,
    onToggleFullscreen: handleToggleFullscreen,
    onToggleMute: handleToggleMute,
    onVolumeChange: handleVolumeChange,
    onClose: handleClose,
    onActivity: showControls,
  });
  // Remux: el vídeo empieza en play.start dentro de la película y solo
  // llega hasta lo convertido; la barra va en tiempo de la película.
  const offset = play?.start ?? 0;
  const total = play?.duration;

  // "Seguir viendo": por dónde va, cada poco, al pausar y al cerrar (con
  // keepalive: la página puede estar cerrándose).
  const progressRef = useRef({ progress, offset, total, binge: current?.binge_group });
  useEffect(() => {
    progressRef.current = { progress, offset, total, binge: current?.binge_group };
  });
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !play) return;
    const save = (keepalive = false) => {
      const { progress: p, offset: off, total: tot, binge } = progressRef.current;
      if (!p || !(video.currentTime > 0)) return;
      const duration = tot ?? (Number.isFinite(video.duration) ? video.duration : 0);
      void api
        .putOnlineProgress({ ...p, position: off + video.currentTime, duration, binge_group: binge }, keepalive)
        .catch(() => {});
    };
    const timer = window.setInterval(() => {
      if (!video.paused) save();
    }, SAVE_EVERY_MS);
    const onPause = () => save();
    const onHide = () => save(true);
    const onEnd = () => {
      save();
      onEndedRef.current?.(progressRef.current.binge);
    };
    video.addEventListener("pause", onPause);
    video.addEventListener("ended", onEnd);
    window.addEventListener("pagehide", onHide);
    return () => {
      window.clearInterval(timer);
      video.removeEventListener("pause", onPause);
      video.removeEventListener("ended", onEnd);
      window.removeEventListener("pagehide", onHide);
      save(true);
    };
  }, [play]);
  const seekTo = useCallback(
    (target: number) => {
      const video = videoRef.current;
      if (!video) return;
      if (!total) {
        handleSeek(target);
        return;
      }
      const t = Math.min(Math.max(0, target), total);
      const converted = Number.isFinite(video.duration) ? video.duration : 0;
      const rel = t - offset;
      if (rel >= 0 && rel < converted - 1) {
        handleSeek(rel);
        return;
      }
      // Fuente de corrido: no hay otra conversión que empiece ahí; lo más
      // lejos, lo ya convertido.
      if (play?.sequential) {
        handleSeek(Math.max(0, Math.min(rel, converted - 1)));
        return;
      }
      // Fuera de lo convertido: otra conversión que empieza ahí.
      setPhase({ kind: "trying", idx, audio: audioReq, start: t, force: forceReq, why: "salto" });
    },
    [handleSeek, total, offset, idx, audioReq, forceReq, play?.sequential],
  );
  const skipBy = useCallback(
    (delta: number) => {
      const video = videoRef.current;
      if (video) seekTo(offset + video.currentTime + delta);
    },
    [seekTo, offset],
  );
  const { handleSurfaceClick } = useTapSeekGestures({
    isMobile,
    onSingleTap: handleSurfaceTap,
    onZoneSkip: (dir) => skipBy(dir === "back" ? -10 : 10),
  });

  // Audio: las pistas del fichero (remux en el servidor) o las de la lista.
  const remuxAudio = useMemo(
    () =>
      // De corrido, otra pista sería empezar desde 0: sin menú.
      play?.audio && play.audio.length > 1 && !play.sequential
        ? buildPickerTracksFromDB(
            play.audio.map((a) => ({
              stream_type: "audio",
              codec: a.codec,
              language: a.language ?? null,
              title: a.title ?? null,
              channels: a.channels ?? null,
              is_default: a.default ?? false,
            })),
            locale,
            locale === "es" ? "Predeterminado" : "Default",
          )
        : [],
    [play, locale],
  );
  const audioTracks = remuxAudio.length > 0 ? remuxAudio : hlsAudio.tracks;
  const currentAudio = remuxAudio.length > 0 ? (play?.audio_index ?? 0) : hlsAudio.current;
  const onAudioTrackChange = (trackId: number) => {
    if (trackId === currentAudio) return;
    if (remuxAudio.length > 0) {
      // Otra pista es otra conversión: empieza donde iba.
      const at = offset + (videoRef.current?.currentTime ?? 0);
      setPhase({ kind: "trying", idx, audio: trackId, start: at > 1 ? at : undefined, force: forceReq, why: "audio" });
      return;
    }
    if (hlsRef.current) hlsRef.current.audioTrack = trackId;
    setHlsAudio((s) => ({ ...s, current: trackId }));
  };

  // Se pidió un idioma que esta fuente no tiene: decirlo, no sonar en
  // inglés sin avisar. Solo cuando se conocen sus pistas.
  const wantLang = normaliseLanguage(lang);
  const knownLangs = play?.audio?.map((a) => normaliseLanguage(a.language ?? "")) ?? hlsAudio.tracks.map((a) => normaliseLanguage(a.lang));
  const missingLang =
    !!play && wantLang !== "" && knownLangs.length > 0 && knownLangs.some(Boolean) && !knownLangs.includes(wantLang);

  const sourceInfo = current && (
    <>
      {play?.sequential && (
        <p className="min-w-0 truncate text-xs text-white/60">
          {t("online.sequentialSource", { defaultValue: "Esta fuente no deja saltar más allá de lo cargado" })}
        </p>
      )}
      {missingLang && (
        <p className="min-w-0 truncate text-xs font-medium text-amber-300" role="status">
          {t("online.noAudioInLang", {
            lang: languageLabel(wantLang, locale),
            defaultValue: `Esta fuente no tiene audio en ${languageLabel(wantLang, locale)}`,
          })}
        </p>
      )}
      {(skipNote || autoOther) && (
        <p className="min-w-0 truncate text-xs font-medium text-amber-300" role="status">
          {skipNote ?? t("online.fallbackOtherLang")}
        </p>
      )}
      <p className="hidden min-w-0 truncate text-xs text-white/70 sm:block" aria-live="polite">
        {t("online.sourceOf", {
          n: idx + 1,
          total: candidates.length,
          defaultValue: `Fuente ${idx + 1} de ${candidates.length}`,
        })}
        {" · "}
        {current.addon}
        {current.label && ` · ${current.label}`}
      </p>
      {candidates.length > 1 && (
        <button
          type="button"
          onClick={() => next(idx, offset + (videoRef.current?.currentTime ?? 0), forceReq, "manual")}
          className={`${PLAYER_GLASS} inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-3 py-2 text-xs text-white hover:bg-white/15`}
        >
          <SkipForward className="size-3.5" aria-hidden />
          {t("online.nextSource", { defaultValue: "Otra fuente" })}
        </button>
      )}
    </>
  );

  const trying = phase.kind === "trying";

  return (
    // El onClick gestiona tocar para pausar / mostrar controles; las
    // teclas van por usePlayerKeyboard a nivel de ventana.
    <div
      ref={containerRef}
      className="fixed inset-0 z-[60] bg-black select-none"
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onMouseMove={trying ? handleMouseMove : undefined}
      onMouseLeave={trying ? handleMouseLeave : undefined}
      onClick={trying ? handleSurfaceClick : undefined}
    >
      {/* Siempre montado: los oyentes de los controles se enganchan una vez. */}
      <video
        ref={videoRef}
        playsInline
        controlsList="nodownload noremoteplayback"
        data-testid="online-video"
        className={trying ? "absolute inset-0 size-full object-contain" : "hidden"}
        onClick={(e) => e.stopPropagation()}
        onDoubleClick={(e) => {
          e.stopPropagation();
          handleToggleFullscreen();
        }}
      />

      {trying && (
        <div
          role="toolbar"
          aria-label={t("player.controlsLabel", { defaultValue: "Controles del reproductor" })}
          className={[
            "absolute inset-0 transition-opacity duration-300",
            controlsVisible ? "opacity-100" : "pointer-events-none opacity-0",
          ].join(" ")}
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <PlayerControls
            visible={controlsVisible}
            isPlaying={isPlaying}
            currentTime={play ? offset + currentTime : (startReq ?? 0)}
            duration={duration}
            buffered={offset + buffered}
            volume={volume}
            isMuted={isMuted}
            isFullscreen={isFullscreen}
            audioTracks={audioTracks}
            subtitleTracks={[]}
            currentAudioTrack={currentAudio}
            currentSubtitleTrack={-1}
            playbackRate={playbackRate}
            onPlayPause={togglePlayPause}
            onSeek={seekTo}
            onVolumeChange={handleVolumeChange}
            onToggleMute={handleToggleMute}
            onToggleFullscreen={handleToggleFullscreen}
            onAudioTrackChange={onAudioTrackChange}
            onSubtitleTrackChange={() => {}}
            onPlaybackRateChange={setPlaybackRate}
            onMenuOpenChange={(open) => (open ? keepControlsVisible() : showControls())}
            onSkip={skipBy}
            onClose={handleClose}
            title={title}
            topRight={sourceInfo}
          />
        </div>
      )}

      {!trying && (
        <div className="absolute inset-0 flex flex-col">
          <div className="flex items-center gap-3 px-4 py-3">
            <p className="min-w-0 flex-1 truncate text-sm font-semibold text-white">{title}</p>
            <button
              type="button"
              onClick={onClose}
              aria-label={t("common.close", { defaultValue: "Cerrar" })}
              className="flex size-9 shrink-0 items-center justify-center rounded-full text-white/80 hover:bg-white/10"
            >
              <X className="size-5" />
            </button>
          </div>
          <div className="flex flex-1 items-center justify-center">
            {phase.kind === "loading" && (
              <p className="text-sm text-white/60">{t("online.searching", { defaultValue: "Buscando fuentes…" })}</p>
            )}
            {phase.kind === "none" && limited.length > 0 && (
              <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
                <p className="text-sm text-white/80">
                  {t("online.limited", {
                    addon: limited.map((l) => l.addon).join(", "),
                    seconds: Math.max(...limited.map((l) => l.retry_in)),
                  })}
                </p>
                <button
                  type="button"
                  onClick={() => void streams.refetch().then(() => setPhase({ kind: "loading" }))}
                  className="rounded-full bg-white px-4 py-2 text-sm font-semibold text-black hover:bg-white/85"
                >
                  {t("common.retry", { defaultValue: "Reintentar" })}
                </button>
              </div>
            )}
            {phase.kind === "none" && limited.length === 0 && (
              <NoSources
                streams={streams.data}
                isAdmin={isAdmin}
                onRetry={() => void streams.refetch().then(() => setPhase({ kind: "loading" }))}
              />
            )}
            {phase.kind === "busy" && (
              <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
                <p className="text-sm text-white/80">{t("online.torrentsBusy")}</p>
                <button
                  type="button"
                  onClick={() => setPhase({ kind: "trying", idx: phase.idx, why: "manual" })}
                  className="rounded-full bg-white px-4 py-2 text-sm font-semibold text-black hover:bg-white/85"
                >
                  {t("common.retry", { defaultValue: "Reintentar" })}
                </button>
              </div>
            )}
            {phase.kind === "exhausted" && (
              <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
                <p className="text-sm text-white/80">
                  {t("online.allFailed", { defaultValue: "Ninguna fuente ha funcionado." })}
                </p>
                {heavy.length > 0 && (
                  <>
                    <p className="text-xs text-white/60">
                      {t("online.convertAnywayDesc", {
                        count: heavy.length,
                        defaultValue: "Hay fuentes que habría que convertir, y este servidor no tiene GPU.",
                      })}
                    </p>
                    <button
                      type="button"
                      onClick={() => {
                        const first = candidates.findIndex((c) => heavy.includes(c.key));
                        if (first >= 0) setPhase({ kind: "trying", idx: first, force: true });
                      }}
                      className="rounded-full bg-white px-4 py-2 text-sm font-semibold text-black hover:bg-white/85"
                    >
                      {t("online.convertAnyway", { defaultValue: "Convertir igualmente (usa mucha CPU)" })}
                    </button>
                  </>
                )}
                <button
                  type="button"
                  // Las claves de las fuentes viven en la memoria del
                  // servidor: tras un reinicio solo vale una lista nueva.
                  onClick={() => void streams.refetch().then(() => setPhase({ kind: "loading" }))}
                  className="rounded-full bg-white px-4 py-2 text-sm font-semibold text-black hover:bg-white/85"
                >
                  {t("common.retry", { defaultValue: "Reintentar" })}
                </button>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
