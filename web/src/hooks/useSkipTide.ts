import { useCallback, useEffect, useRef, useState, type RefObject } from "react";

interface UseSkipTideOptions {
  videoRef: RefObject<HTMLVideoElement | null>;
  onSeek: (seconds: number) => void;
}

/** Saltos relativos (±10 s) y la marea que los enseña (SeekTide). */
export function useSkipTide({ videoRef, onSeek }: UseSkipTideOptions) {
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
      onSeek(Math.min(Math.max(0, video.currentTime + delta), max));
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
    [videoRef, onSeek],
  );

  useEffect(
    () => () => {
      if (tideTimerRef.current !== null) {
        window.clearTimeout(tideTimerRef.current);
      }
    },
    [],
  );

  return { tide, skipBy };
}
