import { useEffect, useRef, type RefObject } from "react";
import { api } from "@/api/client";
import type { AddonPlay, OnlineProgress } from "@/api/types";

/** Lo que se guarda en "Seguir viendo" (la posición la pone el reproductor). */
export type ProgressTarget = Omit<OnlineProgress, "position" | "duration" | "binge_group" | "updated_at">;

// Cada cuánto se guarda por dónde va (y al pausar y al cerrar).
const SAVE_EVERY_MS = 15_000;

/**
 * Guarda por dónde va y avisa al acabar. Tiene que montarse antes que
 * useSourceAttach: al cerrar, los efectos se limpian en orden y aquel suelta
 * el vídeo (load() lo deja en 0); detrás, la última posición se perdía.
 */
export function useOnlineProgress({
  videoRef,
  play,
  progress,
  bingeGroup,
  onEnded,
}: {
  videoRef: RefObject<HTMLVideoElement | null>;
  play?: AddonPlay;
  progress?: ProgressTarget;
  /** La release que suena: el siguiente episodio prueba antes la misma. */
  bingeGroup?: string;
  onEnded?: (bingeGroup?: string) => void;
}) {
  const offset = play?.start ?? 0;
  const total = play?.duration;
  const onEndedRef = useRef(onEnded);
  useEffect(() => {
    onEndedRef.current = onEnded;
  }, [onEnded]);

  // "Seguir viendo": por dónde va, cada poco, al pausar y al cerrar (con
  // keepalive: la página puede estar cerrándose).
  const progressRef = useRef({ progress, offset, total, bingeGroup });
  useEffect(() => {
    progressRef.current = { progress, offset, total, bingeGroup };
  });
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !play) return;
    const save = (keepalive = false) => {
      const { progress: p, offset: off, total: tot, bingeGroup: binge } = progressRef.current;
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
      onEndedRef.current?.(progressRef.current.bingeGroup);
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
  }, [videoRef, play]);
}
