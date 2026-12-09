import { m } from "framer-motion";

export interface Poster {
  id: string;
  src: string;
}

interface BackdropProps {
  /** Color del perfil bajo el cursor: tiñe el fondo. */
  hoveredHex: string | null;
  /** Fondos borrosos del catálogo. Vacío cuando hay muro de pósters: los
   *  dos juntos recargan demasiado. */
  backdrops: string[];
}

/** Fondo: auroras, mosaico borroso del catálogo, tinte del perfil y viñeta. */
export function Backdrop({ hoveredHex, backdrops }: BackdropProps) {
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
          <div className="grid size-full grid-cols-2 sm:grid-cols-3 md:grid-cols-4">
            {backdrops.map((url) => (
              <div key={url} className="size-full bg-cover bg-center" style={{ backgroundImage: `url(${url})` }} />
            ))}
          </div>
        </div>
      )}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 transition-opacity duration-500"
        style={{
          opacity: hoveredHex ? 1 : 0,
          background: hoveredHex ? `radial-gradient(45% 55% at 50% 55%, ${hoveredHex}55 0%, transparent 70%)` : "transparent",
        }}
      />
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 bg-gradient-to-b from-bg-base/60 via-transparent to-bg-base/95"
      />
    </>
  );
}

/** Seis pósters del catálogo, algo girados como si estuvieran sobre una mesa. */
export function PosterWall({ posters }: { posters: Poster[] }) {
  return (
    <m.div
      initial="hidden"
      animate="show"
      variants={{ hidden: {}, show: { transition: { staggerChildren: 0.07, delayChildren: 0.3 } } }}
      className="grid w-full max-w-md grid-cols-3 gap-4"
      aria-hidden="true"
    >
      {posters.map((p, i) => {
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
            <img src={p.src} alt="" loading="lazy" className="size-full object-cover" />
          </m.div>
        );
      })}
    </m.div>
  );
}
