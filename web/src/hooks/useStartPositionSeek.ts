import { useEffect, useRef } from "react";
import type { RefObject } from "react";

interface UseStartPositionSeekOptions {
  videoRef: RefObject<HTMLVideoElement | null>;
  /**
   * Seconds to seek to on first `canplay`. Falsy / 0 → no seek.
   * Hace falta en direct play y HLS nativo (Safari); con hls.js lo
   * aplica ya su `startPosition` y este seek cae en el mismo punto.
   */
  startPosition: number | undefined;
  /**
   * Identidad del media stream. Cuando cambia (audio swap →
   * master.m3u8 con nuevo ?audio=N) se resetea el gate para que
   * el siguiente canplay re-seekee al startPosition actualizado.
   * Sin esto, cambiar de dub mientras reproduces te dejaba en
   * frame 0 del nuevo transcode (el ref ya estaba a true).
   */
  sourceKey: string | null;
}

/**
 * Aplica un seek inicial a `startPosition` en el primer evento
 * `canplay` del `<video>`. Sin gate, el listener volvería a
 * dispararse cada vez que el buffer recupera y nos teletransportaría
 * al startPosition cada canplay. Con el gate, se aplica una vez por
 * sourceKey y se resetea cuando el stream cambia.
 */
export function useStartPositionSeek({
  videoRef,
  startPosition,
  sourceKey,
}: UseStartPositionSeekOptions): void {
  // sourceKey para el que ya se aplicó el seek. Un solo efecto: con un
  // reset aparte, al cambiar de audio (cambian sourceKey y startPosition
  // a la vez) el listener veía el gate aún cerrado y no se registraba.
  const seekedForRef = useRef<string | null | undefined>(undefined);

  useEffect(() => {
    const video = videoRef.current;
    if (!video || !startPosition || seekedForRef.current === sourceKey) return;

    const onCanPlay = () => {
      if (seekedForRef.current !== sourceKey) {
        video.currentTime = startPosition;
        seekedForRef.current = sourceKey;
      }
    };

    video.addEventListener("canplay", onCanPlay);
    return () => video.removeEventListener("canplay", onCanPlay);
  }, [videoRef, startPosition, sourceKey]);
}
