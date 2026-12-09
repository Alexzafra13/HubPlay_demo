import { useMemo } from "react";
import { m } from "framer-motion";
import { useItems } from "@/api/hooks";
import type { MediaItem } from "@/api/types";

// CinematicBackdrop — the layered canvas. Three or four layers
// depending on whether we're rendering the poster wall:
//
//   1. Aurora gradients (always).
//   2. Backdrop blur-mosaic (only when there's NO poster wall —
//      otherwise the wall + mosaic compete and the page reads
//      busy. With a wall, the wall is the "this is your library"
//      signal and the canvas stays calm aurora-only).
//   3. Hover ambient tint — radial bleed in the hovered profile's
//      palette colour. Always on.
//   4. Vertical vignette for card-edge contrast.
export function CinematicBackdrop({
  hoveredHex,
  hasWall,
}: {
  hoveredHex: string | null;
  hasWall: boolean;
}) {
  const { data } = useItems(
    { limit: 12, sort_by: "date_added", sort_order: "desc" },
    { staleTime: 5 * 60 * 1000, retry: false },
  );
  const backdrops = useMemo(() => {
    if (hasWall) return []; // el wall reemplaza al mosaico como señal del catálogo
    const items = (data?.items ?? []) as MediaItem[];
    // flatMap = map + filter en una pasada (descarta entradas sin
    // backdrop_url y se queda con los 12 primeros).
    return items.flatMap((it) => (it.backdrop_url ? [it.backdrop_url] : [])).slice(0, 12);
  }, [data, hasWall]);

  return (
    <>
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0"
        style={{
          background: [
            "radial-gradient(60% 70% at 18% 22%, rgba(45, 212, 191, 0.30) 0%, transparent 65%)",
            "radial-gradient(55% 65% at 82% 78%, rgba(13, 148, 136, 0.25) 0%, transparent 60%)",
            "radial-gradient(35% 40% at 50% 95%, rgba(244, 114, 182, 0.08) 0%, transparent 70%)",
          ].join(", "),
        }}
      />
      {backdrops.length > 0 && (
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 overflow-hidden opacity-[0.07]"
          style={{ filter: "blur(10px) saturate(1.4)" }}
        >
          <div className="grid size-full grid-cols-2 gap-0 sm:grid-cols-3 md:grid-cols-4">
            {backdrops.map((url) => (
              // La URL ya es única por backdrop (la API no devuelve duplicados).
              <div
                key={url}
                className="size-full bg-cover bg-center"
                style={{ backgroundImage: `url(${url})` }}
              />
            ))}
          </div>
        </div>
      )}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 transition-opacity duration-500"
        style={{
          opacity: hoveredHex ? 1 : 0,
          background: hoveredHex
            ? `radial-gradient(45% 55% at 50% 55%, ${hoveredHex}55 0%, transparent 70%)`
            : "transparent",
        }}
      />
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 bg-gradient-to-b from-bg-base/60 via-transparent to-bg-base/95"
      />
    </>
  );
}

// PosterWall — the right-hand showcase. Six posters in a 3-col
// grid with subtle staggered entry + per-tile float so the wall
// reads as alive without requiring a video loop. Each tile gets
// a tiny rotation (alternating direction) for a casual "spread on
// a table" feel rather than a perfectly grid-aligned mosaic.
export function PosterWall({
  posters,
}: {
  posters: { id: string; src: string; title: string }[];
}) {
  return (
    <m.div
      initial="hidden"
      animate="show"
      variants={{
        hidden: {},
        show: {
          transition: {
            staggerChildren: 0.07,
            delayChildren: 0.3,
          },
        },
      }}
      className="grid w-full max-w-md grid-cols-3 gap-4"
      aria-hidden="true" // decorative — the picker beside it owns the meaning
    >
      {posters.map((p, i) => {
        // Alternate tilt + small vertical offset so the grid feels
        // hand-arranged rather than CSS-perfect. The middle column
        // sits flush; outer columns lean a few degrees.
        const tilt = i % 3 === 0 ? -2 : i % 3 === 2 ? 2 : 0;
        const offsetY = i % 3 === 1 ? -8 : 0;
        return (
          <m.div
            key={p.id}
            variants={{
              hidden: { opacity: 0, y: 18, rotate: tilt },
              show: { opacity: 1, y: offsetY, rotate: tilt },
            }}
            transition={{ duration: 0.5, ease: [0.22, 0.61, 0.36, 1] }}
            className="aspect-[2/3] overflow-hidden rounded-xl bg-bg-card shadow-2xl ring-1 ring-white/5"
          >
            <img
              src={p.src}
              alt=""
              loading="lazy"
              className="size-full object-cover"
            />
          </m.div>
        );
      })}
    </m.div>
  );
}
