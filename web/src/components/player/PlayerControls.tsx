import { useCallback, useRef, useState, type FC } from "react";
import { useTranslation } from "react-i18next";
import { TimeDisplay } from "./TimeDisplay";
import { SeekBar, type ChapterMarker, type TrickplayProps } from "./SeekBar";
import { TrackButton } from "./PickerButton";
import { SettingsButton, type PlaybackMethod, type QualityLevel } from "./SettingsButton";
import { ControlButton, VolumeControl } from "./ControlButton";
import {
  AudioIcon,
  BackIcon,
  ExitFullscreenIcon,
  FullscreenIcon,
  HeartIcon,
  LargePauseIcon,
  LargePlayIcon,
  PauseIcon,
  PiPIcon,
  PlayIcon,
  SkipBackIcon,
  SkipForwardIcon,
  SubtitleIcon,
} from "./icons";
import { enrichAudioTracks, type AudioStreamInfo, type AudioTrack } from "./audioTracks";

interface SubtitleTrack {
  id: number;
  name: string;
  lang: string;
  /** Se graba en la imagen al transcodificar (PGS, DVDSUB, ASS): elegirlo
   *  reinicia el stream. */
  burnIn?: boolean;
}

// Constante y no `= []`: la misma referencia en cada render.
const NO_QUALITY_LEVELS: QualityLevel[] = [];

interface PlayerControlsProps {
  isPlaying: boolean;
  currentTime: number;
  duration: number;
  buffered: number;
  volume: number;
  isMuted: boolean;
  isFullscreen: boolean;
  audioTracks: AudioTrack[];
  /** Pistas de audio de la BD: añaden códec y canales a cada opción
   *  ("English · TrueHD 7.1"). */
  audioStreams?: AudioStreamInfo[];
  subtitleTracks: SubtitleTrack[];
  qualityLevels?: QualityLevel[];
  chapters?: ChapterMarker[];
  trickplay?: TrickplayProps;
  currentAudioTrack: number;
  currentSubtitleTrack: number;
  /** -1 = automática. */
  currentQuality?: number;
  playbackRate?: number;
  onPlayPause: () => void;
  onSeek: (time: number) => void;
  onVolumeChange: (volume: number) => void;
  onToggleMute: () => void;
  onToggleFullscreen: () => void;
  onAudioTrackChange: (id: number) => void;
  onSubtitleTrackChange: (id: number) => void;
  onQualityChange?: (id: number) => void;
  onPlaybackRateChange?: (rate: number) => void;
  /** true mientras haya algún menú abierto, para no ocultar los controles. */
  onMenuOpenChange?: (anyOpen: boolean) => void;
  /** Salto relativo (±10 s). */
  onSkip: (deltaSeconds: number) => void;
  /** Sin handler (navegador sin soporte) no hay botón. */
  onTogglePiP?: () => void;
  isFavorite?: boolean;
  /** Sin handler (p. ej. items de amigos) no hay corazón. */
  onToggleFavorite?: () => void;
  onClose: () => void;
  title?: string;
  /** Logo del título; si no hay, el texto. */
  logoUrl?: string;
  playbackMethod?: PlaybackMethod;
  /** "1080p" junto al método cuando se transcodifica. */
  transcodeProfileLabel?: string;
}

const PlayerControls: FC<PlayerControlsProps> = ({
  isPlaying,
  currentTime,
  duration,
  buffered,
  volume,
  isMuted,
  isFullscreen,
  audioTracks,
  audioStreams,
  subtitleTracks,
  qualityLevels = NO_QUALITY_LEVELS,
  chapters,
  trickplay,
  currentAudioTrack,
  currentSubtitleTrack,
  currentQuality = -1,
  playbackRate = 1,
  onPlayPause,
  onSeek,
  onVolumeChange,
  onToggleMute,
  onToggleFullscreen,
  onAudioTrackChange,
  onSubtitleTrackChange,
  onQualityChange,
  onPlaybackRateChange,
  onMenuOpenChange,
  onSkip,
  onTogglePiP,
  isFavorite,
  onToggleFavorite,
  onClose,
  title,
  logoUrl,
  playbackMethod,
  transcodeProfileLabel,
}) => {
  const { t } = useTranslation();

  // Cambiar la key reinicia la animación: el arco de ±10 s gira hacia el
  // salto y el corazón late.
  const [skipPulse, setSkipPulse] = useState({ back: 0, fwd: 0 });
  const [favPulse, setFavPulse] = useState(0);

  // Junta los tres menús en un solo "hay alguno abierto".
  const openMenusRef = useRef(new Set<string>());
  const reportMenu = useCallback(
    (key: string) => (open: boolean) => {
      if (open) openMenusRef.current.add(key);
      else openMenusRef.current.delete(key);
      onMenuOpenChange?.(openMenusRef.current.size > 0);
    },
    [onMenuOpenChange],
  );

  const trackLabel = (tr: { id: number; name: string; lang: string }) =>
    tr.name || tr.lang || t("playerControls.trackFallback", { n: tr.id + 1 });

  const audioOptions = (audioStreams?.length ? enrichAudioTracks(audioTracks, audioStreams) : audioTracks).map(
    (tr) => ({ id: tr.id, label: trackLabel(tr) }),
  );
  const subtitleOptions = subtitleTracks.map((tr) => ({
    id: tr.id,
    label: trackLabel(tr),
    sublabel: tr.burnIn
      ? t("playerControls.subtitlesBurnInHint", { defaultValue: "Integrado · reinicia el stream" })
      : undefined,
  }));

  const skip = (delta: number) => {
    onSkip(delta);
    setSkipPulse((p) => (delta < 0 ? { ...p, back: p.back + 1 } : { ...p, fwd: p.fwd + 1 }));
  };

  return (
    <div className="absolute inset-0 z-10 flex flex-col justify-between">
      <div className="pointer-events-none absolute inset-x-0 top-0 h-32 bg-gradient-to-b from-black/70 to-transparent" />
      <div className="pointer-events-none absolute inset-x-0 bottom-0 h-40 bg-gradient-to-t from-black/80 to-transparent" />

      <div className="relative flex items-center gap-3 px-4 pt-4">
        <button
          type="button"
          onClick={onClose}
          className="cursor-pointer rounded-full p-2 text-white/80 transition-colors hover:bg-white/10 hover:text-white"
          aria-label={t("playerControls.back")}
        >
          <BackIcon />
        </button>
        {logoUrl ? (
          <img
            src={logoUrl}
            alt={title ?? ""}
            loading="eager"
            decoding="async"
            className="h-8 w-auto max-w-[60vw] object-contain object-left drop-shadow-[0_2px_12px_rgba(0,0,0,0.7)] sm:h-10 sm:max-w-[40vw]"
          />
        ) : (
          title && <h2 className="truncate text-sm font-medium text-white/90">{title}</h2>
        )}
      </div>

      <div className="relative flex items-center justify-center">
        <button
          type="button"
          onClick={onPlayPause}
          className="cursor-pointer rounded-full bg-black/30 p-4 text-white/90 backdrop-blur-sm transition-all duration-200 hover:bg-black/50 hover:text-white"
          aria-label={isPlaying ? t("playerControls.pause") : t("playerControls.play")}
        >
          {isPlaying ? <LargePauseIcon /> : <LargePlayIcon />}
        </button>
      </div>

      <div className="relative flex flex-col gap-2 px-4 pb-4">
        <SeekBar
          currentTime={currentTime}
          duration={duration}
          buffered={buffered}
          chapters={chapters}
          trickplay={trickplay}
          onSeek={onSeek}
        />

        <div className="flex items-center gap-1 sm:gap-2">
          <ControlButton label={t("playerControls.skipBack")} onClick={() => skip(-10)}>
            <span
              key={skipPulse.back}
              className={skipPulse.back > 0 ? "inline-flex animate-[hp-skip-nudge-back_280ms_ease-out]" : "inline-flex"}
            >
              <SkipBackIcon />
            </span>
          </ControlButton>
          <ControlButton
            label={isPlaying ? t("playerControls.pause") : t("playerControls.play")}
            onClick={onPlayPause}
          >
            {isPlaying ? <PauseIcon /> : <PlayIcon />}
          </ControlButton>
          <ControlButton label={t("playerControls.skipForward")} onClick={() => skip(10)}>
            <span
              key={skipPulse.fwd}
              className={skipPulse.fwd > 0 ? "inline-flex animate-[hp-skip-nudge-fwd_280ms_ease-out]" : "inline-flex"}
            >
              <SkipForwardIcon />
            </span>
          </ControlButton>

          <TimeDisplay currentTime={currentTime} duration={duration} />
          <div className="flex-1" />

          {onToggleFavorite && (
            <ControlButton
              label={isFavorite ? t("playerControls.favoriteRemove") : t("playerControls.favoriteAdd")}
              pressed={!!isFavorite}
              className="relative"
              style={isFavorite ? { color: "var(--color-accent-light)" } : undefined}
              onClick={() => {
                setFavPulse((n) => n + 1);
                onToggleFavorite();
              }}
            >
              {favPulse > 0 && (
                <span
                  key={`ring-${favPulse}`}
                  aria-hidden="true"
                  className="pointer-events-none absolute inset-1 animate-[hp-fav-ring_520ms_ease-out_forwards] rounded-full"
                  style={{ boxShadow: "0 0 0 1.5px var(--color-accent), 0 0 14px var(--color-accent-glow)" }}
                />
              )}
              <span
                key={`heart-${favPulse}`}
                className={favPulse > 0 ? "inline-flex animate-[hp-fav-burst_450ms_ease-out]" : "inline-flex"}
              >
                <HeartIcon filled={!!isFavorite} />
              </span>
            </ControlButton>
          )}

          {audioOptions.length > 0 && (
            <TrackButton
              label={t("playerControls.audio")}
              icon={AudioIcon}
              options={audioOptions}
              currentId={currentAudioTrack}
              onSelect={onAudioTrackChange}
              onOpenChange={reportMenu("audio")}
            />
          )}
          <TrackButton
            label={t("playerControls.subtitles")}
            icon={SubtitleIcon}
            options={subtitleOptions}
            currentId={currentSubtitleTrack}
            offLabel={t("playerControls.subtitlesOff")}
            onSelect={onSubtitleTrackChange}
            onOpenChange={reportMenu("subs")}
          />
          <SettingsButton
            qualityLevels={qualityLevels}
            currentQuality={currentQuality}
            onQualityChange={onQualityChange}
            playbackRate={playbackRate}
            onPlaybackRateChange={onPlaybackRateChange}
            playbackMethod={playbackMethod}
            transcodeProfileLabel={transcodeProfileLabel}
            onOpenChange={reportMenu("settings")}
          />

          <VolumeControl
            volume={volume}
            isMuted={isMuted}
            onVolumeChange={onVolumeChange}
            onToggleMute={onToggleMute}
          />
          {onTogglePiP && (
            <ControlButton label={t("playerControls.pip")} onClick={onTogglePiP}>
              <PiPIcon />
            </ControlButton>
          )}
          <ControlButton
            label={isFullscreen ? t("playerControls.exitFullscreen") : t("playerControls.fullscreen")}
            onClick={onToggleFullscreen}
          >
            {isFullscreen ? <ExitFullscreenIcon /> : <FullscreenIcon />}
          </ControlButton>
        </div>
      </div>
    </div>
  );
};

export { PlayerControls };
