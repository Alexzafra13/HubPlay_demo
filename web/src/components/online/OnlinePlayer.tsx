import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import Hls from "hls.js";
import { SkipForward, X } from "lucide-react";
import { api } from "@/api/client";
import { useOnlineStreams } from "@/api/hooks/online";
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
import { buildPickerTracksFromDB, type AudioTrack } from "@/components/player/audioTracks";
import { PLAYER_GLASS } from "@/components/player/playerGlass";
import { normaliseLanguage } from "@/utils/playbackPrefs";
import { sortByLanguage, useAudioLang } from "./audioLang";
import type { AddonPlay } from "@/api/types";

// Sin datos en este tiempo, la fuente se da por muerta y se pasa a la
// siguiente: mejor que dejar al usuario mirando un spinner.
export const STALL_MS = 20_000;

type Phase =
  | { kind: "loading" }
  | { kind: "none" } // ningún add-on dio fuentes
  // audio: pista pedida a mano (sin ella, la del idioma de la app).
  // start: verla desde ese segundo (salto a lo aún sin convertir).
  | { kind: "trying"; idx: number; play?: AddonPlay; audio?: number; start?: number }
  | { kind: "exhausted" };

// La pista del idioma pedido; si no está, la inglesa (como el servidor).
function pickByLanguage(tracks: { lang: string }[], lang: string): number {
  for (const want of [normaliseLanguage(lang), "eng"]) {
    const i = tracks.findIndex((t) => want !== "" && normaliseLanguage(t.lang) === want);
    if (i >= 0) return i;
  }
  return -1;
}

export function OnlinePlayer({
  type,
  id,
  title,
  lang: langProp,
  onClose,
}: {
  type: string;
  /** Id de la película o del episodio ("tt0903747:1:1"). */
  id: string;
  title: string;
  /** Idioma de audio elegido en la ficha (ISO 639). */
  lang?: string;
  onClose: () => void;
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
  const streams = useOnlineStreams(type, id);
  const candidates = useMemo(() => sortByLanguage(streams.data ?? [], orderLang), [streams.data, orderLang]);
  // Mientras carga, la fase sale de la lista: la primera fuente o ninguna.
  let phase = phaseState;
  if (phase.kind === "loading" && streams.isError) phase = { kind: "none" };
  else if (phase.kind === "loading" && streams.data) phase = candidates.length > 0 ? { kind: "trying", idx: 0 } : { kind: "none" };

  // Pasa a la siguiente fuente (o se acaba la lista). at: el punto de la
  // película por el que iba, para seguir ahí y no volver al principio.
  const next = useCallback(
    (from: number, at?: number) =>
      setPhase(
        from + 1 < candidates.length
          ? { kind: "trying", idx: from + 1, start: at && at > 1 ? at : undefined }
          : { kind: "exhausted" },
      ),
    [candidates.length],
  );

  const langRef = useRef(lang);
  useEffect(() => {
    langRef.current = lang;
  }, [lang]);

  const idx = phase.kind === "trying" ? phase.idx : -1;
  const play = phase.kind === "trying" ? phase.play : undefined;
  const audioReq = phase.kind === "trying" ? phase.audio : undefined;
  const startReq = phase.kind === "trying" ? phase.start : undefined;

  // 1) Preguntar al servidor cómo se reproduce la fuente actual.
  useEffect(() => {
    if (idx < 0 || play) return;
    let cancelled = false;
    const opts: { lang: string; audio?: number; start?: number } = { lang };
    if (audioReq !== undefined) opts.audio = audioReq;
    if (startReq) opts.start = startReq;
    api
      .addonPlay(candidates[idx].key, opts)
      .then((p) => !cancelled && setPhase({ kind: "trying", idx, play: p, audio: audioReq, start: startReq }))
      .catch(() => !cancelled && next(idx, startReq));
    return () => {
      cancelled = true;
    };
  }, [idx, play, audioReq, startReq, candidates, next, lang]);

  // 2) Engancharla al <video>; cualquier fallo o un atasco → la siguiente.
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !play) return;
    let hls: Hls | null = null;
    // Con conversión el servidor ya empieza en play.start; si no (directo
    // o lista del add-on), el salto lo hace el reproductor.
    const resume = play.start === undefined ? (startReq ?? 0) : 0;
    const fail = () => next(idx, (play.start ?? 0) + video.currentTime || startReq);
    const stall = window.setTimeout(fail, STALL_MS);
    const ok = () => window.clearTimeout(stall);
    const seekResume = () => {
      if (resume > 0) video.currentTime = resume;
    };
    video.addEventListener("loadeddata", ok);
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
      video.removeEventListener("loadeddata", ok);
      video.removeEventListener("error", fail);
      video.removeEventListener("loadedmetadata", seekResume);
      hls?.destroy();
      hlsRef.current = null;
      setHlsAudio({ tracks: [], current: -1 });
      video.removeAttribute("src");
      video.load();
    };
  }, [play, idx, next, startReq]);

  const current = idx >= 0 ? candidates[idx] : undefined;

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
      // Fuera de lo convertido: otra conversión que empieza ahí.
      setPhase({ kind: "trying", idx, audio: audioReq, start: t });
    },
    [handleSeek, total, offset, idx, audioReq],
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
      play?.audio && play.audio.length > 1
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
      setPhase({ kind: "trying", idx, audio: trackId, start: at > 1 ? at : undefined });
      return;
    }
    if (hlsRef.current) hlsRef.current.audioTrack = trackId;
    setHlsAudio((s) => ({ ...s, current: trackId }));
  };

  const sourceInfo = current && (
    <>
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
          onClick={() => next(idx, offset + (videoRef.current?.currentTime ?? 0))}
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
            {phase.kind === "none" && (
              <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
                <p className="text-sm text-white/80">
                  {t("online.noSources", { defaultValue: "Ninguna fuente de streaming tiene este título." })}
                </p>
                {isAdmin && (
                  <Link to="/admin/sources" className="text-sm text-accent hover:underline">
                    {t("online.addSource", { defaultValue: "Añadir fuente de streaming" })}
                  </Link>
                )}
              </div>
            )}
            {phase.kind === "exhausted" && (
              <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
                <p className="text-sm text-white/80">
                  {t("online.allFailed", { defaultValue: "Ninguna fuente ha funcionado." })}
                </p>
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
