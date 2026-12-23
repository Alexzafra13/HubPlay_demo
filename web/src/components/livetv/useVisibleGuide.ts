import { useEffect, useState, type RefObject } from "react";
import type { Channel } from "@/api/types";
import type { GuideLayout } from "./epgLayout";
import { GUIDE_BLOCK_MS, guideBlocks, useGuide, type Guide } from "./useGuide";

// Lo que se ve va redondeado: moverse un poco no cambia lo que se pide.
const ROW_STEP = 20;
const HOUR_MS = 60 * 60 * 1000;
// Entre dos cambios de lo que se pide mientras se arrastra la guía.
const THROTTLE_MS = 200;

/** La guía de las filas y las horas a la vista de la rejilla. */
export function useVisibleGuide(
  scrollRef: RefObject<HTMLElement | null>,
  { channels, windowStart, layout, known }: { channels: Channel[]; windowStart: number; layout: GuideLayout; known: Guide },
): Guide {
  const [view, setView] = useState({ first: 0, last: 0, from: 0, to: 0 });

  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const read = () => {
      const left = windowStart + el.scrollLeft / layout.pxPerMs;
      const right = left + Math.max(0, el.clientWidth - layout.channelCol) / layout.pxPerMs;
      // Una hora de más a cada lado: al arrastrar ya está ahí.
      const blocks = guideBlocks(left - HOUR_MS, right + HOUR_MS);
      const step = layout.rowHeight * ROW_STEP;
      const next = {
        first: Math.floor(el.scrollTop / step) * ROW_STEP,
        last: Math.ceil((el.scrollTop + el.clientHeight) / step) * ROW_STEP,
        from: blocks[0],
        to: blocks[blocks.length - 1] + GUIDE_BLOCK_MS,
      };
      setView((v) =>
        v.first === next.first && v.last === next.last && v.from === next.from && v.to === next.to ? v : next,
      );
    };
    let timer = 0;
    const onMove = () => {
      if (timer) return;
      timer = window.setTimeout(() => {
        timer = 0;
        read();
      }, THROTTLE_MS);
    };
    read();
    el.addEventListener("scroll", onMove, { passive: true });
    window.addEventListener("resize", onMove);
    return () => {
      window.clearTimeout(timer);
      el.removeEventListener("scroll", onMove);
      window.removeEventListener("resize", onMove);
    };
  }, [scrollRef, windowStart, layout]);

  return useGuide(
    channels.slice(view.first, view.last).map((c) => c.id),
    view,
    { known },
  );
}
