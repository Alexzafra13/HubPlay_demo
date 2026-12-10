import { Fragment } from "react";
import type { FC, ReactNode } from "react";
import type { MediaStream } from "@/api/types";
import { MediaMeta } from "./MediaMeta";

// Datos de la portada en líneas cortas en vez de una fila de chips:
//   3 ago 2007 · 1h 55m · ★ 7.4 · [16]
//   Acción · Misterio · Suspense
//   [1080P] [H264] [AAC 5.1] [3 subtítulos]
// La info del medio estaba al final de la página; ahora se ve al entrar.

interface HeroFactsProps {
  date?: string | null;
  duration?: string | null;
  rating?: number | null;
  contentRating?: string | null;
  genres?: string[] | null;
  streams?: MediaStream[] | null;
  /** "Termina a las 23:45", como Jellyfin. */
  endsAt?: string | null;
  /** Algo más en la primera línea (p. ej. episodios vistos). */
  extra?: ReactNode;
}

export const HeroFacts: FC<HeroFactsProps> = ({ date, duration, rating, contentRating, genres, streams, endsAt, extra }) => {
  const parts: { key: string; node: ReactNode }[] = [];
  if (date) parts.push({ key: "date", node: <span className="font-medium text-white">{date}</span> });
  if (duration) parts.push({ key: "duration", node: <span>{duration}</span> });
  if (rating != null)
    parts.push({
      key: "rating",
      node: (
        <span className="inline-flex items-center gap-1 font-medium text-amber-400">
          <svg className="size-3.5" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
            <path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z" />
          </svg>
          {rating.toFixed(1)}
        </span>
      ),
    });
  if (endsAt) parts.push({ key: "ends", node: <span>{endsAt}</span> });
  if (contentRating)
    parts.push({
      key: "content",
      node: <span className="rounded border border-white/35 px-1.5 text-xs font-semibold leading-5">{contentRating}</span>,
    });

  const shownGenres = genres?.slice(0, 3) ?? [];

  return (
    <>
      {parts.length > 0 && (
        <div className="flex flex-wrap items-center justify-center gap-x-2 gap-y-1 text-sm text-white/80 drop-shadow md:justify-start">
          {parts.map((p, i) => (
            <Fragment key={p.key}>
              {i > 0 && <span aria-hidden className="text-white/40">·</span>}
              {p.node}
            </Fragment>
          ))}
        </div>
      )}
      {shownGenres.length > 0 && (
        <p className="text-sm text-white/70 drop-shadow">{shownGenres.join(" · ")}</p>
      )}
      {extra}
      {streams && streams.length > 0 && <MediaMeta streams={streams} />}
    </>
  );
};
