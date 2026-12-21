import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { ArrowLeft, Maximize, Minimize, Volume2, VolumeX } from "lucide-react";
import { api } from "@/api/client";
import type { HubTVSlot } from "@/api/types";
import { useHls } from "@/hooks/useHls";
import { useStartPositionSeek } from "@/hooks/useStartPositionSeek";
import { useStreamSessionCleanup } from "@/hooks/useStreamSessionCleanup";
import { useNowTick } from "@/hooks/useNowTick";
import type { PlayerSourceInfo } from "@/pages/itemDetail/usePlayback";
import { clockLabel, progressOf } from "./broadcast";

// La pantalla de un canal de HubPlay TV, como la tele: el vídeo y nada
// más (no se adelanta ni se vuelve atrás). Al tocar salen unos mandos
// mínimos que se esconden solos: volver, qué echan, sonido y pantalla
// completa. El grafismo (logo del canal, anuncios) va encima, aparte.

const HIDE_MS = 3_000;

export function TVScreen({
  slot,
  channelName,
  source,
  startPosition,
  onEnded,
  onPlaying,
  onClose,
  onError,
}: {
  slot: HubTVSlot;
  channelName: string;
  source: PlayerSourceInfo;
  startPosition: number;
  onEnded: () => void;
  /** El vídeo ya se ve (se quita la cortinilla). */
  onPlaying: () => void;
  onClose: () => void;
  onError: () => void;
}) {
  const { t, i18n } = useTranslation();
  const itemId = slot.item_id!;
  const videoRef = useRef<HTMLVideoElement>(null);
  const boxRef = useRef<HTMLDivElement>(null);
  const [chrome, setChrome] = useState(true);
  const [muted, setMuted] = useState(false);
  const [full, setFull] = useState(false);
  const now = useNowTick(15_000);

  const { error } = useHls({
    videoRef,
    masterPlaylistUrl: source.masterPlaylistUrl,
    directUrl: source.directUrl,
    playbackMethod: source.playbackMethod,
    sessionToken: "",
    startPosition,
  });
  useStartPositionSeek({ videoRef, startPosition, sourceKey: itemId });
  useStreamSessionCleanup(itemId);
  // Al cambiar de programa o salir, se suelta el ffmpeg de este.
  useEffect(() => () => void api.stopStreamSession(itemId).catch(() => {}), [itemId]);

  useEffect(() => {
    if (error) onError();
  }, [error, onError]);

  // Los mandos se esconden solos.
  useEffect(() => {
    if (!chrome) return;
    const id = setTimeout(() => setChrome(false), HIDE_MS);
    return () => clearTimeout(id);
  }, [chrome]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !document.fullscreenElement) onClose();
    };
    const onFs = () => setFull(!!document.fullscreenElement);
    window.addEventListener("keydown", onKey);
    document.addEventListener("fullscreenchange", onFs);
    return () => {
      window.removeEventListener("keydown", onKey);
      document.removeEventListener("fullscreenchange", onFs);
    };
  }, [onClose]);

  const toggleFull = () => {
    if (document.fullscreenElement) void document.exitFullscreen();
    else void boxRef.current?.requestFullscreen?.();
  };

  return (
    <div
      ref={boxRef}
      className="fixed inset-0 z-50 select-none bg-black"
      onPointerMove={() => setChrome(true)}
      onClick={() => setChrome(true)}
    >
      <video
        ref={videoRef}
        autoPlay
        playsInline
        muted={muted}
        onEnded={onEnded}
        onPlaying={onPlaying}
        onCanPlay={(e) => void e.currentTarget.play().catch(() => {})}
        className="absolute inset-0 size-full object-contain"
      />
      <div
        className={`pointer-events-none absolute inset-0 transition-opacity duration-300 ${chrome ? "opacity-100" : "opacity-0"}`}
      >
        <div className="absolute inset-x-0 top-0 h-32 bg-gradient-to-b from-black/70 to-transparent" />
        <div className="absolute inset-x-0 bottom-0 h-40 bg-gradient-to-t from-black/80 to-transparent" />
        <button
          type="button"
          onClick={onClose}
          aria-label={t("common.close")}
          className="pointer-events-auto absolute left-4 top-4 flex size-11 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur hover:bg-black/60 md:left-6 md:top-6"
        >
          <ArrowLeft className="size-5" />
        </button>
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
            onClick={() => setMuted((m) => !m)}
            aria-label={muted ? t("playerControls.unmute") : t("playerControls.mute")}
            className="pointer-events-auto flex size-11 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur hover:bg-black/60"
          >
            {muted ? <VolumeX className="size-5" /> : <Volume2 className="size-5" />}
          </button>
          <button
            type="button"
            onClick={toggleFull}
            aria-label={full ? t("playerControls.exitFullscreen") : t("playerControls.fullscreen")}
            className="pointer-events-auto flex size-11 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur hover:bg-black/60"
          >
            {full ? <Minimize className="size-5" /> : <Maximize className="size-5" />}
          </button>
        </div>
      </div>
    </div>
  );
}
