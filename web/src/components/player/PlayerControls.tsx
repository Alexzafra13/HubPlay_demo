import { useCallback, useRef, useState } from "react";
import type { FC } from "react";
import { useTranslation } from "react-i18next";
import { TimeDisplay } from "./TimeDisplay";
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
import type { SubtitleTrack, QualityLevel, ChapterMarker, TrickplayProps } from "./playerControlsTypes";
import { SeekBar } from "./SeekBar";
import { type TrackOption, TrackButton, SettingsButton } from "./TrackMenus";
import { VolumeControl } from "./VolumeControl";

// Default vacío para `qualityLevels`. Constante de módulo en lugar de
// `= []` inline para que la identidad se mantenga estable entre renders
// y los hooks que la reciben no se invaliden.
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
  /**
   * DB-side audio MediaStreams (same item, different source). Cross-
   * referenced with `audioTracks` to enrich each picker entry with
   * codec + channel count ("English · TrueHD 7.1") — the bare
   * hls.js name ("English") hides the difference between a stereo
   * AAC track and the lossless 7.1 sibling on the same release.
   */
  audioStreams?: AudioStreamInfo[];
  subtitleTracks: SubtitleTrack[];
  qualityLevels?: QualityLevel[];
  // Seek bar chapter markers. Optional — when absent or empty the
  // bar renders unchanged. When present, each entry becomes a 2-px
  // tick on the bar; hovering reveals the title.
  chapters?: ChapterMarker[];
  // Trickplay (preview thumbnails). When provided, the SeekBar
  // shows a sub-image of the sprite at the cursor position on
  // hover. Absent = legacy bar (no preview tooltip).
  trickplay?: TrickplayProps;
  currentAudioTrack: number;
  currentSubtitleTrack: number;
  /** -1 = auto / ABR. */
  currentQuality?: number;
  /** Current playback rate (1.0 = normal). */
  playbackRate?: number;
  onPlayPause: () => void;
  onSeek: (time: number) => void;
  onVolumeChange: (volume: number) => void;
  onToggleMute: () => void;
  onToggleFullscreen: () => void;
  onAudioTrackChange: (id: number) => void;
  onSubtitleTrackChange: (id: number) => void;
  onQualityChange?: (id: number) => void;
  /** Called with the new playback rate (e.g. 1.5). Renders the
   *  Velocidad section in the Ajustes sheet when provided. */
  onPlaybackRateChange?: (rate: number) => void;
  /** Called whenever a picker (Audio / Subs / Ajustes) opens or
   *  closes. The parent uses this to pin the controls-visible state
   *  while a sheet is up, so the 3-second auto-hide timer can't
   *  evict the sheet's containing overlay mid-interaction. */
  onMenuOpenChange?: (anyOpen: boolean) => void;
  /** Salto relativo en segundos (los botones ±10s lo llaman con
   *  -10/+10). El padre aplica el clamp y dispara el SeekTide. */
  onSkip: (deltaSeconds: number) => void;
  /** Picture-in-Picture. Ausente = navegador sin soporte (Firefox
   *  sin flag, iframes sin allow) → el botón no se renderiza. */
  onTogglePiP?: () => void;
  /** Favorito del item en reproducción. Ausente onToggleFavorite =
   *  superficie sin user-data (p. ej. peer) → corazón oculto. */
  isFavorite?: boolean;
  onToggleFavorite?: () => void;
  onClose: () => void;
  title?: string;
  /**
   * Optional title-treatment logo URL. Rendered as an image in the
   * top bar in place of the plain text title when present — keeps
   * visual continuity with the hero / detail surfaces the user just
   * came from. The text title is the fallback.
   */
  logoUrl?: string;
  /**
   * Active playback method — "direct_play" / "direct_stream" /
   * "transcode". Drives the colour tint on the Ajustes button (the
   * gear icon picks up green for "free" paths or amber for transcode
   * so the operator sees the session state without opening anything).
   * Inside the Ajustes sheet the method is shown as a banner above
   * the Calidad section.
   */
  playbackMethod?: "direct_play" | "direct_stream" | "transcode";
  /**
   * Optional resolution / quality label appended next to the method
   * inside the Ajustes sheet banner (e.g. "1080p"). Hidden for
   * direct_play / direct_stream because those don't pick a profile.
   */
  transcodeProfileLabel?: string;
}

// Icons live in `./icons.tsx`; audio enrichment helpers in
// `./audioTracks.ts`. Kept out of this file so it stays a pure
// presentation component (composition + props mapping).

// ─── Click-away helper ──────────────────────────────────────────────────────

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

  // Contadores de pulso para re-disparar las animaciones por remount
  // (key): el arco de los botones ±10s gira en la dirección del salto;
  // el corazón late + emite su anillo de glow.
  const [skipPulse, setSkipPulse] = useState({ back: 0, fwd: 0 });
  const [favPulse, setFavPulse] = useState(0);

  // Aggregate the open state of the three pickers (Audio, Subs,
  // Settings) into one boolean and bubble it up. The parent uses
  // it to pin the controls overlay so the auto-hide timer can't
  // evict the sheet mid-interaction.
  //
  // `reportMenu` returns an event handler — it's wired into Radix
  // `onOpenChange`, which fires from user interaction, never during
  // render. useCallback keeps the identity stable for the React 19
  // ref-access rule, which would otherwise flag the inner closure
  // as accessing `openMenusRef.current` during render.
  const openMenusRef = useRef(new Set<string>());
  const reportMenu = useCallback(
    (key: string) => (open: boolean) => {
      if (open) openMenusRef.current.add(key);
      else openMenusRef.current.delete(key);
      onMenuOpenChange?.(openMenusRef.current.size > 0);
    },
    [onMenuOpenChange],
  );

  // Audio picker labels enriched with codec + channels when the
  // DB-side stream list is available. Match by language + index
  // within language (see audioTracks.ts).
  const enrichedAudioTracks = audioStreams && audioStreams.length > 0
    ? enrichAudioTracks(audioTracks, audioStreams)
    : audioTracks;

  const audioOptions: TrackOption[] = enrichedAudioTracks.map((tr) => ({
    id: tr.id,
    label: tr.name || tr.lang || t("playerControls.trackFallback", { n: tr.id + 1 }),
  }));

  const subtitleOptions: TrackOption[] = subtitleTracks.map((tr) => ({
    id: tr.id,
    label: tr.name || tr.lang || t("playerControls.trackFallback", { n: tr.id + 1 }),
    // Burn-in entries get a small inline tag ("integrado") next to
    // the name so the user can distinguish them from native HLS
    // sub tracks. Defined as a free-text sublabel rather than a
    // structured badge so existing TrackOption consumers don't have
    // to grow a new field — the picker renders sublabel beneath the
    // label exactly the way it already does for audio.
    sublabel: tr.burnIn
      ? t("playerControls.subtitlesBurnInHint", {
          defaultValue: "Integrado · reinicia el stream",
        })
      : undefined,
  }));

  return (
    <div className="absolute inset-0 flex flex-col justify-between z-10">
      {/* Gradient overlays for readability */}
      <div className="absolute inset-x-0 top-0 h-32 bg-gradient-to-b from-black/70 to-transparent pointer-events-none" />
      <div className="absolute inset-x-0 bottom-0 h-40 bg-gradient-to-t from-black/80 to-transparent pointer-events-none" />

      {/* Top bar — back button + brand mark / title.
          Method pill removed in 2026-05-12 redesign: the same info now
          lives on the Ajustes button (gear) below as a colour tint +
          label, removing the redundant chrome up here. */}
      <div className="relative flex items-center gap-3 px-4 pt-4">
        <button
          type="button"
          onClick={onClose}
          className="p-2 rounded-full text-white/80 hover:text-white hover:bg-white/10 transition-colors cursor-pointer"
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
            className="h-8 sm:h-10 max-w-[60vw] sm:max-w-[40vw] w-auto object-contain object-left drop-shadow-[0_2px_12px_rgba(0,0,0,0.7)]"
          />
        ) : title ? (
          <h2 className="text-sm font-medium text-white/90 truncate">
            {title}
          </h2>
        ) : null}
      </div>

      {/* Center play/pause — bigger hit target on mobile. */}
      <div className="relative flex items-center justify-center">
        <button
          type="button"
          onClick={onPlayPause}
          className="p-4 rounded-full text-white/90 hover:text-white bg-black/30 hover:bg-black/50 backdrop-blur-sm transition-all duration-200 cursor-pointer"
          aria-label={isPlaying ? t("playerControls.pause") : t("playerControls.play")}
        >
          {isPlaying ? <LargePauseIcon /> : <LargePlayIcon />}
        </button>
      </div>

      {/* Bottom bar */}
      <div className="relative flex flex-col gap-2 px-4 pb-4">
        <SeekBar
          currentTime={currentTime}
          duration={duration}
          buffered={buffered}
          chapters={chapters}
          trickplay={trickplay}
          onSeek={onSeek}
        />

        {/* Controls row. Layout (left → right):
            Play · Time · ··· · Audio · Subs · Ajustes (with method
            tint) · Volume · Fullscreen.
            Search-online-subs moved INSIDE the subs picker (no longer
            a top-level button) — same pattern as Plex. */}
        <div className="flex items-center gap-1 sm:gap-2">
          {/* Saltos ±10s. En touch eran imprescindibles (sin teclado,
              la única forma de saltar era arrastrar la barra). El arco
              del icono gira en la dirección del salto al pulsar —
              remount por key con el contador de pulso. */}
          <button
            type="button"
            onClick={() => {
              onSkip(-10);
              setSkipPulse((p) => ({ ...p, back: p.back + 1 }));
            }}
            className="p-2 sm:p-1.5 rounded-(--radius-sm) text-white/80 hover:text-white hover:bg-white/10 transition-colors cursor-pointer"
            aria-label={t("playerControls.skipBack")}
          >
            <span
              key={skipPulse.back}
              className={
                skipPulse.back > 0
                  ? "inline-flex animate-[hp-skip-nudge-back_280ms_ease-out]"
                  : "inline-flex"
              }
            >
              <SkipBackIcon />
            </span>
          </button>

          <button
            type="button"
            onClick={onPlayPause}
            className="p-2 sm:p-1.5 rounded-(--radius-sm) text-white/80 hover:text-white hover:bg-white/10 transition-colors cursor-pointer"
            aria-label={isPlaying ? t("playerControls.pause") : t("playerControls.play")}
          >
            {isPlaying ? <PauseIcon /> : <PlayIcon />}
          </button>

          <button
            type="button"
            onClick={() => {
              onSkip(10);
              setSkipPulse((p) => ({ ...p, fwd: p.fwd + 1 }));
            }}
            className="p-2 sm:p-1.5 rounded-(--radius-sm) text-white/80 hover:text-white hover:bg-white/10 transition-colors cursor-pointer"
            aria-label={t("playerControls.skipForward")}
          >
            <span
              key={skipPulse.fwd}
              className={
                skipPulse.fwd > 0
                  ? "inline-flex animate-[hp-skip-nudge-fwd_280ms_ease-out]"
                  : "inline-flex"
              }
            >
              <SkipForwardIcon />
            </span>
          </button>

          <TimeDisplay currentTime={currentTime} duration={duration} />

          <div className="flex-1" />

          {onToggleFavorite && (
            <button
              type="button"
              onClick={() => {
                setFavPulse((n) => n + 1);
                onToggleFavorite();
              }}
              className="relative p-2 sm:p-1.5 rounded-(--radius-sm) text-white/80 hover:text-white hover:bg-white/10 transition-colors cursor-pointer"
              style={isFavorite ? { color: "var(--color-accent-light)" } : undefined}
              aria-label={
                isFavorite
                  ? t("playerControls.favoriteRemove")
                  : t("playerControls.favoriteAdd")
              }
              aria-pressed={!!isFavorite}
            >
              {favPulse > 0 && (
                <span
                  key={`ring-${favPulse}`}
                  aria-hidden="true"
                  className="pointer-events-none absolute inset-1 rounded-full animate-[hp-fav-ring_520ms_ease-out_forwards]"
                  style={{ boxShadow: "0 0 0 1.5px var(--color-accent), 0 0 14px var(--color-accent-glow)" }}
                />
              )}
              <span
                key={`heart-${favPulse}`}
                className={
                  favPulse > 0
                    ? "inline-flex animate-[hp-fav-burst_450ms_ease-out]"
                    : "inline-flex"
                }
              >
                <HeartIcon filled={!!isFavorite} />
              </span>
            </button>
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
            <button
              type="button"
              onClick={onTogglePiP}
              className="p-2 sm:p-1.5 rounded-(--radius-sm) text-white/80 hover:text-white hover:bg-white/10 transition-colors cursor-pointer"
              aria-label={t("playerControls.pip")}
            >
              <PiPIcon />
            </button>
          )}

          <button
            type="button"
            onClick={onToggleFullscreen}
            className="p-2 sm:p-1.5 rounded-(--radius-sm) text-white/80 hover:text-white hover:bg-white/10 transition-colors cursor-pointer"
            aria-label={isFullscreen ? t("playerControls.exitFullscreen") : t("playerControls.fullscreen")}
          >
            {isFullscreen ? <ExitFullscreenIcon /> : <FullscreenIcon />}
          </button>
        </div>
      </div>
    </div>
  );
};

export { PlayerControls };
