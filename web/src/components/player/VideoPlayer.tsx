import { useEffect, useRef, useState, useCallback } from "react";
import type { FC } from "react";
import { useTranslation } from "react-i18next";
import { api } from "@/api/client";
import { usePlayerStore } from "@/store/player";
import { useHls } from "@/hooks/useHls";
import { useControlsVisibility } from "@/hooks/useControlsVisibility";
import { useIsMobile } from "@/hooks/useIsMobile";
import { usePlayerKeyboard } from "@/hooks/usePlayerKeyboard";
import { useProgressReporter } from "@/hooks/useProgressReporter";
import { useTrickplay } from "@/hooks/useTrickplay";
import { useVideoPlaybackEvents } from "@/hooks/useVideoPlaybackEvents";
import { useFederatedSubs } from "@/hooks/useFederatedSubs";
import { usePlayerOverlays } from "@/hooks/usePlayerOverlays";
import { useSubtitleOverlay } from "@/hooks/useSubtitleOverlay";
import { usePlayerActions } from "@/hooks/usePlayerActions";
import { useFullscreenSync } from "@/hooks/useFullscreenSync";
import { useStartPositionSeek } from "@/hooks/useStartPositionSeek";
import { useStreamSessionCleanup } from "@/hooks/useStreamSessionCleanup";
import { useTapSeekGestures } from "@/hooks/useTapSeekGestures";
import { useVideoElementSync } from "@/hooks/useVideoElementSync";
import { PlayerControls } from "./PlayerControls";
import { SeekTide } from "./SeekTide";
import { UpNextOverlay } from "./UpNextOverlay";
import { KeyboardHelpOverlay } from "./KeyboardHelpOverlay";
import { SkipSegmentButton } from "./SkipSegmentButton";
import { BackdropLoadingOverlay } from "./BackdropLoadingOverlay";
import { ErrorOverlay } from "./ErrorOverlay";
import { useSubtitleSelection } from "@/hooks/useSubtitleSelection";
import { useAudioSelection } from "@/hooks/useAudioSelection";
import { useQualitySelection } from "@/hooks/useQualitySelection";
import type { VideoPlayerProps } from "./videoPlayerProps";

// Soporte PiP del navegador, evaluado una vez. Firefox estable y los
// WebKit sin la API no lo exponen — sin soporte, el botón ni se monta
// (en iOS el PiP de vídeo va por la UI nativa del sistema).
const pipSupported =
  typeof document !== "undefined" &&
  "pictureInPictureEnabled" in document &&
  document.pictureInPictureEnabled;

// ─── Props ───────────────────────────────────────────────────────────────────

const VideoPlayer: FC<VideoPlayerProps> = ({
  itemId,
  peerId,
  peerStreamSessionId,
  peerItem,
  audioStreamIndex = -1,
  onAudioStreamSelected,
  qualities,
  quality,
  onQualitySelected,
  masterPlaylistUrl,
  directUrl,
  playbackMethod,
  startPosition,
  knownDuration,
  title,
  logoUrl,
  backdropUrl,
  nextUp,
  isFavorite,
  onToggleFavorite,
  chapters,
  segments,
  audioStreams,
  subtitleStreams,
  burnSubtitleIndex = -1,
  initialTextSubtitleIndex,
  onBurnSubtitleSelected,
  onClose,
  onEnded: onEndedCallback,
  reportProgress = true,
}) => {
  const { t, i18n } = useTranslation();
  const videoRef = useRef<HTMLVideoElement>(null);
  const containerRef = useRef<HTMLDivElement>(null);

  // Zustand as single source of truth for volume/mute/fullscreen
  const volume = usePlayerStore((s) => s.volume);
  const isMuted = usePlayerStore((s) => s.isMuted);
  const isFullscreen = usePlayerStore((s) => s.isFullscreen);
  const setVolume = usePlayerStore((s) => s.setVolume);
  const toggleMute = usePlayerStore((s) => s.toggleMute);
  const setFullscreen = usePlayerStore((s) => s.setFullscreen);

  const {
    upNextActive,
    showHelp,
    handleEnded: handleVideoEnded,
    handleUpNextConfirm,
    handleUpNextCancel,
    toggleHelp,
    closeHelp,
  } = usePlayerOverlays({
    itemId,
    hasNextUp: !!nextUp,
    onEndedCallback: onEndedCallback,
  });

  // Subtítulos federados (useFederatedSubs). Sus IDs empiezan en
  // FEDERATED_TRACK_ID_BASE para distinguirlos de los HLS.
  const { federatedSubs, activeFederatedSubIndex, setActiveFederatedSubIndex } =
    useFederatedSubs({ peerId, peerStreamSessionId });

  // Subtítulo de texto embebido activo (índice absoluto del stream). Lleva
  // el itemId: al pasar de episodio la derivación da null sola.
  const [localSubPick, setLocalSubPick] = useState<{
    itemId: string;
    index: number;
  } | null>(() =>
    // Elegido en la ficha antes de reproducir.
    initialTextSubtitleIndex != null ? { itemId, index: initialTextSubtitleIndex } : null,
  );
  const activeLocalSubIndex =
    localSubPick && localSubPick.itemId === itemId ? localSubPick.index : null;
  const setActiveLocalSubIndex = useCallback(
    (idx: number | null) => {
      setLocalSubPick(idx === null ? null : { itemId, index: idx });
    },
    [itemId],
  );

  // ─── Hooks ─────────────────────────────────────────────────────────────────

  // Antes que useHls: al cerrar, los efectos se limpian en este orden y
  // useHls suelta el vídeo (load() lo deja en 0). Detrás, el guardado final
  // de la posición no llegaba a hacerse.
  useProgressReporter(videoRef, itemId, peerId, peerItem, reportProgress);

  const {
    error,
    audioTracks,
    subtitleTracks,
    qualityLevels: hlsLevels,
    currentAudioTrack,
    currentSubtitleTrack,
    currentQuality: currentHlsLevel,
    setAudioTrack,
    setSubtitleTrack,
    setQuality: setHlsLevel,
  } = useHls({
    videoRef,
    masterPlaylistUrl,
    directUrl,
    playbackMethod,
      startPosition,
  });

  // Rompe el ciclo useVideoPlaybackEvents ↔ useControlsVisibility: se
  // rellena tras el commit y los listeners lo leen en cada disparo.
  const controlsRef = useRef<{
    showControls: () => void;
    keepControlsVisible: () => void;
  }>({ showControls: () => {}, keepControlsVisible: () => {} });

  const { isPlaying, currentTime, duration, buffered, firstFrameReady } =
    useVideoPlaybackEvents({
      videoRef,
      itemId,
      peerId,
      knownDuration,
      onEnded: handleVideoEnded,
      onActivity: () => controlsRef.current.showControls(),
      onSettled: () => controlsRef.current.keepControlsVisible(),
    });

  const {
    controlsVisible,
    showControls,
    hideControls,
    handleMouseMove,
    handleMouseLeave,
    keepControlsVisible,
  } = useControlsVisibility(isPlaying);

  useEffect(() => {
    controlsRef.current.showControls = showControls;
    controlsRef.current.keepControlsVisible = keepControlsVisible;
  }, [showControls, keepControlsVisible]);

  // En táctil un toque muestra/oculta los controles; en escritorio pausa.
  const isMobile = useIsMobile();

  // Velocidad solo para esta sesión: al recargar vuelve a 1×.
  const [playbackRate, setPlaybackRate] = useState(1);

  // Miniaturas de la barra: la primera petición las genera (5-30 s);
  // mientras tanto la barra va sin vista previa.
  const trickplay = useTrickplay(itemId);

  // Sincroniza volume/mute/playbackRate al `<video>`. El sourceKey
  // garantiza que un remount (audio swap, recover) re-aplique el
  // rate elegido — sin esto el navegador vuelve a 1× nativamente.
  useVideoElementSync({
    videoRef,
    volume,
    isMuted,
    playbackRate,
    sourceKey: masterPlaylistUrl ?? directUrl,
  });

  // ─── Playback controls ──────────────────────────────────────────────────

  const {
    togglePlayPause,
    handleSurfaceTap,
    handleSeek,
    handleVolumeChange,
    handleToggleMute,
    handleToggleFullscreen,
    handleClose,
    handleTogglePiP,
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

  useStreamSessionCleanup(itemId, peerId);

  // ─── Saltos ±10s + marea visual (sello HubPlay) ──────────────────────────
  // El total ACUMULA mientras la marea siga viva (pulsos < 900ms):
  // tres toques rápidos leen "−30 s", no tres animaciones sueltas.
  const [tide, setTide] = useState<{
    dir: "back" | "fwd";
    total: number;
    seq: number;
  } | null>(null);
  const tideTimerRef = useRef<number | null>(null);

  const skipBy = useCallback(
    (delta: number) => {
      const video = videoRef.current;
      if (!video) return;
      const max = Number.isFinite(video.duration)
        ? video.duration
        : Number.POSITIVE_INFINITY;
      handleSeek(Math.min(Math.max(0, video.currentTime + delta), max));
      const dir: "back" | "fwd" = delta < 0 ? "back" : "fwd";
      setTide((prev) =>
        prev && prev.dir === dir
          ? { dir, total: prev.total + Math.abs(delta), seq: prev.seq + 1 }
          : { dir, total: Math.abs(delta), seq: (prev?.seq ?? 0) + 1 },
      );
      if (tideTimerRef.current !== null) {
        window.clearTimeout(tideTimerRef.current);
      }
      tideTimerRef.current = window.setTimeout(() => {
        tideTimerRef.current = null;
        setTide(null);
      }, 900);
    },
    [videoRef, handleSeek],
  );

  useEffect(
    () => () => {
      if (tideTimerRef.current !== null) {
        window.clearTimeout(tideTimerRef.current);
      }
    },
    [],
  );

  // Doble-tap en los tercios laterales (móvil) → saltar. El tap simple
  // conserva el toggle de controles; en desktop el click no cambia.
  const { handleSurfaceClick } = useTapSeekGestures({
    isMobile,
    onSingleTap: handleSurfaceTap,
    onZoneSkip: (dir) => skipBy(dir === "back" ? -10 : 10),
  });

  // ─── Keyboard shortcuts ──────────────────────────────────────────────────

  usePlayerKeyboard({
    videoRef,
    onTogglePlay: togglePlayPause,
    onToggleFullscreen: handleToggleFullscreen,
    onToggleMute: handleToggleMute,
    onVolumeChange: handleVolumeChange,
    onClose: handleClose,
    onActivity: showControls,
    onTogglePiP: () => void handleTogglePiP(),
    onToggleHelp: toggleHelp,
    helpOpen: showHelp,
  });

  // Aplica el offset inicial al primer `canplay`; un cambio de
  // sourceKey (audio swap → nuevo master.m3u8) resetea el gate
  // para que el siguiente canplay re-seekee.
  useStartPositionSeek({
    videoRef,
    startPosition,
    sourceKey: masterPlaylistUrl ?? directUrl,
  });

  // Render propio de subtítulos (PB-44): la pista activa va en
  // "hidden" y los cues se pintan en el overlay de abajo — el render
  // nativo los ponía en el borde inferior del ELEMENTO de vídeo
  // (pantalla completa): pisando los controles, recortados sin
  // safe-area y solapándose entre cues simultáneos en móvil.
  const subtitleOverlayRef = useRef<HTMLDivElement | null>(null);
  const activeManagedSubKey =
    activeLocalSubIndex !== null
      ? `local:${activeLocalSubIndex}`
      : activeFederatedSubIndex !== null
        ? `fed:${activeFederatedSubIndex}`
        : null;
  useSubtitleOverlay({
    videoRef,
    overlayRef: subtitleOverlayRef,
    activeKey: activeManagedSubKey,
  });

  const {
    mergedSubtitleTracks,
    effectiveCurrentSubtitleTrack,
    handleSubtitleTrackChange,
  } = useSubtitleSelection({
    videoRef,
    hlsTracks: subtitleTracks,
    currentHlsTrack: currentSubtitleTrack,
    setHlsTrack: setSubtitleTrack,
    peerId,
    peerStreamSessionId,
    federatedSubs,
    activeFederatedSubIndex,
    setActiveFederatedSubIndex,
    subtitleStreams,
    burnSubtitleIndex,
    onBurnSubtitleSelected,
    activeLocalSubIndex,
    setActiveLocalSubIndex,
  });

  const {
    displayAudioTracks,
    displayCurrentAudioTrack,
    useDbAudioPicker,
    handleAudioTrackChange,
  } = useAudioSelection({
    videoRef,
    i18n,
    hlsAudioTracks: audioTracks,
    currentHlsAudioTrack: currentAudioTrack,
    setHlsAudioTrack: setAudioTrack,
    audioStreams,
    audioStreamIndex,
    onAudioStreamSelected,
  });

  const { qualityLevels, currentQuality, handleQualityChange } = useQualitySelection({
    videoRef,
    hlsLevels,
    currentHlsLevel,
    setHlsLevel,
    qualities,
    quality,
    onQualitySelected,
  });

  useFullscreenSync(setFullscreen);

  // ─── Render ──────────────────────────────────────────────────────────────

  return (
    // role="application" indica al lector de pantalla que es un widget
    // interactivo (el player). El onClick gestiona tap-to-pause /
    // tap-to-show-controls; los atajos de teclado los maneja
    // usePlayerKeyboard a nivel window.
    <div
      ref={containerRef}
      role="application"
      aria-label={t("player.label", { defaultValue: "Reproductor de video" })}
      className="fixed inset-0 z-50 bg-black select-none"
      onMouseMove={handleMouseMove}
      onMouseLeave={handleMouseLeave}
      onClick={handleSurfaceClick}
      onKeyDown={(e) => {
        // Tap/Space sobre la superficie despierta los controles
        // (espejo del onClick). El resto de atajos los maneja
        // usePlayerKeyboard a nivel window.
        if (e.key === " " || e.key === "Enter") handleSurfaceTap();
      }}
    >
      {/* Video element. External subtitles ride as a child <track>:
          the browser decodes the WebVTT and renders cues natively, so
          we don't have to plumb anything through hls.js. The label
          prefix ("External:") is the discriminator used by the
          textTracks effect above to enable the right one when a new
          pick lands. crossOrigin is left unset because the endpoint
          is same-origin (cookie auth flows automatically). */}
      <video
        ref={videoRef}
        className="absolute inset-0 size-full object-contain"
        playsInline
        // PiP sí (atajo `p`); se ocultan descargar y reproducción remota.
        controlsList="nodownload noremoteplayback"
        onClick={(e) => e.stopPropagation()}
        onDoubleClick={(e) => {
          e.stopPropagation();
          handleToggleFullscreen();
        }}
      >
        {peerId &&
          peerStreamSessionId &&
          activeFederatedSubIndex !== null &&
          federatedSubs[activeFederatedSubIndex] && (
            <track
              key={`fed:${federatedSubs[activeFederatedSubIndex].index}`}
              kind="subtitles"
              srcLang={federatedSubs[activeFederatedSubIndex].language}
              label={`Federated:${federatedSubs[activeFederatedSubIndex].language || activeFederatedSubIndex}`}
              src={api.federatedSubtitleURL(
                peerId,
                peerStreamSessionId,
                federatedSubs[activeFederatedSubIndex].index,
              )}
            />
          )}
        {activeLocalSubIndex !== null && (
          <track
            key={`local:${activeLocalSubIndex}`}
            kind="subtitles"
            srcLang={
              subtitleStreams?.find((s) => s.index === activeLocalSubIndex)
                ?.language ?? ""
            }
            label={`Local:${activeLocalSubIndex}`}
            src={api.subtitleTrackURL(itemId, activeLocalSubIndex)}
          />
        )}
      </video>

      <BackdropLoadingOverlay
        firstFrameReady={firstFrameReady}
        backdropUrl={backdropUrl}
        logoUrl={logoUrl}
        title={title}
      />

      {error && (
        <ErrorOverlay
          message={error}
          closeLabel={t("playerControls.closePlayer")}
          onClose={handleClose}
        />
      )}

      {/* Marea de salto: feedback de los ±10s (botones y doble-tap). */}
      {tide && (
        <SeekTide dir={tide.dir} totalSeconds={tide.total} seq={tide.seq} />
      )}

      {/* Subtítulos (render propio, PB-44). Sube cuando los controles
          están visibles para no quedar debajo de la barra; con ellos
          ocultos baja a su posición de cine (con safe-area en móvil).
          aria-live off: los lectores de pantalla ya tienen el track. */}
      <div
        ref={subtitleOverlayRef}
        aria-live="off"
        className={[
          "hp-subtitle-overlay pointer-events-none absolute inset-x-0 z-20",
          controlsVisible ? "hp-subtitle-overlay--raised" : "",
        ].join(" ")}
      />

      {/* Capa de controles. Sólo intercepta clicks/teclas para que no
          burbujeen al video (que dispararía play/pause). role="toolbar"
          comunica que contiene controles agrupados al lector de pantalla. */}
      <div
        role="toolbar"
        aria-label={t("player.controlsLabel", {
          defaultValue: "Controles del reproductor",
        })}
        className={[
          "absolute inset-0 transition-opacity duration-300",
          controlsVisible ? "opacity-100" : "opacity-0 pointer-events-none",
        ].join(" ")}
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => e.stopPropagation()}
      >
        <PlayerControls
          visible={controlsVisible}
          isPlaying={isPlaying}
          currentTime={currentTime}
          duration={duration}
          buffered={buffered}
          volume={volume}
          isMuted={isMuted}
          isFullscreen={isFullscreen}
          audioTracks={displayAudioTracks}
          audioStreams={useDbAudioPicker ? undefined : audioStreams}
          subtitleTracks={mergedSubtitleTracks}
          qualityLevels={qualityLevels}
          chapters={chapters}
          currentAudioTrack={displayCurrentAudioTrack}
          currentSubtitleTrack={effectiveCurrentSubtitleTrack}
          currentQuality={currentQuality}
          playbackRate={playbackRate}
          onPlayPause={togglePlayPause}
          onSeek={handleSeek}
          onVolumeChange={handleVolumeChange}
          onToggleMute={handleToggleMute}
          onToggleFullscreen={handleToggleFullscreen}
          onAudioTrackChange={handleAudioTrackChange}
          onSubtitleTrackChange={handleSubtitleTrackChange}
          onQualityChange={handleQualityChange}
          onPlaybackRateChange={setPlaybackRate}
          onMenuOpenChange={(open) => {
            // Con un menú abierto los controles no se ocultan; al
            // cerrarlo vuelve a correr el temporizador.
            if (open) keepControlsVisible();
            else showControls();
          }}
          onSkip={skipBy}
          onTogglePiP={pipSupported ? () => void handleTogglePiP() : undefined}
          isFavorite={isFavorite}
          onToggleFavorite={onToggleFavorite}
          trickplay={
            trickplay.available && trickplay.manifest
              ? {
                  manifest: trickplay.manifest,
                  spriteURL: trickplay.spriteURL,
                }
              : undefined
          }
          onClose={handleClose}
          title={title}
          logoUrl={logoUrl}
          playbackMethod={
            playbackMethod === "direct_play" ||
            playbackMethod === "direct_stream" ||
            playbackMethod === "transcode"
              ? playbackMethod
              : undefined
          }
          // Solo en transcode: en directo el "1080p" mentiría.
          transcodeProfileLabel={
            playbackMethod === "transcode" && currentQuality !== undefined
              ? qualityLevels.find((q) => q.id === currentQuality)?.label
              : undefined
          }
        />
      </div>

      {/* Skip-intro / skip-credits / skip-recap floating button.
          Sits ABOVE the controls (z-30) but below the up-next
          overlay (z-40) so an active up-next prompt can't be
          partially hidden by a stale skip button. The button is
          suppressed entirely while up-next is active because
          control of attention belongs to that prompt at end-of-
          episode time. */}
      {!upNextActive && (
        <SkipSegmentButton
          segments={segments}
          currentTime={currentTime}
          onSkip={handleSeek}
          nextUpAvailable={!!nextUp}
        />
      )}

      {/* Up-next overlay — sits above the controls when active so the
          user's first focus target is the auto-advance prompt rather
          than the (now-stuck) play button. */}
      {upNextActive && nextUp && (
        // role="presentation": el wrapper sólo evita que clicks/teclas
        // burbujeen al video (que dispararía play/pause); el botón
        // interno del overlay es el elemento interactivo real.
        <div
          role="presentation"
          className="absolute inset-0 z-40 flex items-end justify-end p-6 sm:p-10 bg-gradient-to-t from-black/70 via-black/30 to-transparent"
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <UpNextOverlay
            nextUp={nextUp}
            onPlayNow={handleUpNextConfirm}
            onCancel={handleUpNextCancel}
          />
        </div>
      )}

      {/* Keyboard shortcuts overlay (toggled with `?`). z-50 so it
          floats above controls + up-next; backdrop click closes
          since the operator's expectation is "anywhere outside the
          card dismisses". */}
      {showHelp && <KeyboardHelpOverlay onClose={closeHelp} />}
    </div>
  );
};

export { VideoPlayer };
