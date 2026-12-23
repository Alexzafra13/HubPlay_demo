import { useEffect, useEffectEvent, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Maximize, Minimize, Volume2, VolumeX } from "lucide-react";
import { api } from "@/api/client";
import type { HubTVSlot } from "@/api/types";
import { useHls } from "@/hooks/useHls";
import { useStartPositionSeek } from "@/hooks/useStartPositionSeek";
import { useStreamSessionCleanup } from "@/hooks/useStreamSessionCleanup";
import { useNowTick } from "@/hooks/useNowTick";
import type { PlayerSourceInfo } from "@/pages/itemDetail/usePlayback";
import { clockLabel, cutFade, progressOf } from "./broadcast";

// La pantalla de un canal de HubPlay TV, como la tele: el vídeo y nada
// más (no se adelanta ni se vuelve atrás). Al tocar salen unos mandos
// mínimos: qué echan, sonido y pantalla completa. Cuándo se ven lo dice
// HubTVPlayer, que pone encima el grafismo y el botón de cerrar.

export function TVScreen({
  slot,
  channelName,
  source,
  startPosition,
  skew,
  onEnded,
  onPlaying,
  onError,
  chrome,
  full,
  muted,
  onMuted,
  onToggleFull,
}: {
  slot: HubTVSlot;
  channelName: string;
  source: PlayerSourceInfo;
  startPosition: number;
  /** Lo que adelanta este reloj al del canal (ms). */
  skew: number;
  /** Acabó el fichero o su franja (una película, al empezar los créditos). */
  onEnded: () => void;
  /** El vídeo ya se ve (se quita la cortinilla). */
  onPlaying: () => void;
  onError: () => void;
  /** Los mandos, a la vista. */
  chrome: boolean;
  full: boolean;
  muted: boolean;
  onMuted: (muted: boolean) => void;
  /** Ausente donde el navegador no la tiene (iPhone). */
  onToggleFull?: () => void;
}) {
  const { t, i18n } = useTranslation();
  const itemId = slot.item_id!;
  const videoRef = useRef<HTMLVideoElement>(null);
  const now = useNowTick(15_000) - skew;

  const { error } = useHls({
    videoRef,
    masterPlaylistUrl: source.masterPlaylistUrl,
    directUrl: source.directUrl,
    playbackMethod: source.playbackMethod,
    startPosition,
  });
  useStartPositionSeek({ videoRef, startPosition, sourceKey: itemId });
  useStreamSessionCleanup(itemId);
  // Al cambiar de programa o salir, se suelta el ffmpeg de este.
  useEffect(() => () => void api.stopStreamSession(itemId).catch(() => {}), [itemId]);

  const fail = useEffectEvent(onError);
  useEffect(() => {
    if (error) fail();
  }, [error]);

  // El corte: la imagen se va a negro y el sonido con ella.
  const [fading, setFading] = useState(false);
  const onTime = (video: HTMLVideoElement) => {
    const fade = cutFade(slot, video.currentTime);
    if (fade <= 0) return;
    setFading(true);
    video.volume = 1 - fade;
    if (fade < 1 || video.paused) return;
    video.pause();
    onEnded();
  };

  return (
    <div className="absolute inset-0 bg-black">
      <video
        ref={videoRef}
        autoPlay
        playsInline
        muted={muted}
        onEnded={onEnded}
        onPlaying={onPlaying}
        onTimeUpdate={(e) => onTime(e.currentTarget)}
        onCanPlay={(e) => void e.currentTarget.play().catch(() => {})}
        className={`absolute inset-0 size-full object-contain transition-opacity duration-[1400ms] ${fading ? "opacity-0" : ""}`}
      />
      <div
        inert={!chrome}
        className={`pointer-events-none absolute inset-0 transition-opacity duration-300 ${chrome ? "opacity-100" : "opacity-0"}`}
      >
        <div className="absolute inset-x-0 top-0 h-32 bg-gradient-to-b from-black/70 to-transparent" />
        <div className="absolute inset-x-0 bottom-0 h-40 bg-gradient-to-t from-black/80 to-transparent" />
        <div className="absolute inset-x-4 bottom-4 flex items-end gap-4 md:inset-x-8 md:bottom-6">
          <div className="min-w-0 flex-1">
            <p className="text-xs font-semibold uppercase tracking-widest text-white/60">{channelName}</p>
            <p className="truncate text-lg font-semibold text-white md:text-xl">
              {slot.title}
              {slot.subtitle && <span className="font-normal text-white/70"> · {slot.subtitle}</span>}
            </p>
            <div className="mt-2 flex items-center gap-3 text-xs tabular-nums text-white/70">
              <span>{clockLabel(slot.start, i18n.language)}</span>
              <div className="h-1 flex-1 overflow-hidden rounded-full bg-white/20">
                <div className="h-full bg-white/90" style={{ width: `${progressOf(slot, now) * 100}%` }} />
              </div>
              <span>{clockLabel(slot.end, i18n.language)}</span>
            </div>
          </div>
          <button
            type="button"
            onClick={() => onMuted(!muted)}
            aria-label={muted ? t("playerControls.unmute") : t("playerControls.mute")}
            className="pointer-events-auto flex size-11 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur hover:bg-black/60"
          >
            {muted ? <VolumeX className="size-5" /> : <Volume2 className="size-5" />}
          </button>
          {onToggleFull && (
            <button
              type="button"
              onClick={onToggleFull}
              aria-label={full ? t("playerControls.exitFullscreen") : t("playerControls.fullscreen")}
              className="pointer-events-auto flex size-11 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur hover:bg-black/60"
            >
              {full ? <Minimize className="size-5" /> : <Maximize className="size-5" />}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
