import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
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
import { buildPickerTracksFromDB, languageLabel } from "@/components/player/audioTracks";
import { normaliseLanguage } from "@/utils/playbackPrefs";
import { useAudioLang } from "./audioLang";
import { requestOf } from "./onlinePhase";
import { OnlineSourceInfo } from "./OnlineSourceInfo";
import { OnlineSourceStatus } from "./OnlineSourceStatus";
import { useOnlineProgress, type ProgressTarget } from "./useOnlineProgress";
import { useOnlineSource } from "./useOnlineSource";
import { useSourceAttach } from "./useSourceAttach";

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
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  // El audio elegido en la ficha; si no, el de Ajustes o el de la app.
  const appLang = useAudioLang();
  const lang = langProp || appLang;
  const locale: "es" | "en" = i18n.language?.startsWith("en") ? "en" : "es";

  const source = useOnlineSource({ type, id, lang, startAt, preferBinge });
  const { phase, setPhase, candidates, next } = source;
  const { idx, play, audio: audioReq, start: startReq, force: forceReq } = requestOf(phase);
  const current = idx >= 0 ? candidates[idx] : undefined;
  // Este orden importa: ver useOnlineProgress.
  useOnlineProgress({ videoRef, play, progress, bingeGroup: current?.binge_group, onEnded });
  const { hlsAudio, selectHlsAudio } = useSourceAttach(videoRef, source);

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
      // Fuente de corrido: no hay otra conversión que empiece ahí; lo más
      // lejos, lo ya convertido.
      if (play?.sequential) {
        handleSeek(Math.max(0, Math.min(rel, converted - 1)));
        return;
      }
      // Fuera de lo convertido: otra conversión que empieza ahí.
      setPhase({ kind: "trying", idx, audio: audioReq, start: t, force: forceReq, why: "salto" });
    },
    [handleSeek, total, offset, idx, audioReq, forceReq, play?.sequential, setPhase],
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
    selectHlsAudio(trackId);
  };

  // Se pidió un idioma que esta fuente no tiene: decirlo, no sonar en
  // inglés sin avisar. Solo cuando se conocen sus pistas.
  const wantLang = normaliseLanguage(lang);
  const knownLangs = play?.audio?.map((a) => normaliseLanguage(a.language ?? "")) ?? hlsAudio.tracks.map((a) => normaliseLanguage(a.lang));
  const missingLang =
    !!play && wantLang !== "" && knownLangs.length > 0 && knownLangs.some(Boolean) && !knownLangs.includes(wantLang);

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
            topRight={
              current && (
                <OnlineSourceInfo
                  candidate={current}
                  n={idx + 1}
                  total={candidates.length}
                  sequential={play?.sequential}
                  missingLang={missingLang ? languageLabel(wantLang, locale) : undefined}
                  note={source.skipNote ?? (source.autoOther ? t("online.fallbackOtherLang") : undefined)}
                  onNext={() => next(idx, offset + (videoRef.current?.currentTime ?? 0), forceReq, "manual")}
                />
              )
            }
          />
        </div>
      )}

      {!trying && <OnlineSourceStatus source={source} title={title} onClose={onClose} />}
    </div>
  );
}
