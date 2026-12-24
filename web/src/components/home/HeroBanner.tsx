// Portada de Inicio. Qué sale y por qué lo decide el servidor
// (/me/home/hero); aquí solo se pinta: pósteres en el móvil, imagen a todo lo
// ancho en PC y tableta.

import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import type { HomeHeroItem } from "@/api/types";
import { useIsMobile } from "@/hooks/useIsMobile";
import { thumb } from "@/utils/imageUrl";
import { HeroActions, HeroMeta, HeroReason } from "./heroParts";
import { HeroPosters } from "./HeroPosters";
import { detailHref, HERO_BLEED, HERO_POSTER } from "./heroShared";

const HERO_INTERVAL = 8000;
const HERO_HEIGHT = "h-[70vh] min-h-[450px] max-h-[750px]";

export function HeroBanner({ items }: { items: HomeHeroItem[] }) {
  const isMobile = useIsMobile();
  if (items.length === 0) return null;
  return isMobile ? <HeroPosters items={items} /> : <HeroWide items={items} />;
}

export function HeroSkeleton() {
  return (
    <div className="animate-pulse" data-testid="hero-skeleton">
      <div className="flex flex-col items-center gap-5 pb-32 pt-3 md:hidden">
        <div className={`${HERO_POSTER} bg-bg-elevated`} />
        <div className="h-5 w-40 rounded bg-bg-elevated" />
      </div>
      <div className={`hidden md:block ${HERO_HEIGHT}`} style={HERO_BLEED} />
    </div>
  );
}

function HeroWide({ items }: { items: HomeHeroItem[] }) {
  const [current, setCurrent] = useState(0);
  const [paused, setPaused] = useState(false);
  const count = items.length;
  const active = current < count ? current : 0;

  // Vuelve a contar tras cada cambio, también si se ha elegido a mano.
  useEffect(() => {
    if (count < 2 || paused || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const timer = setTimeout(() => setCurrent((active + 1) % count), HERO_INTERVAL);
    return () => clearTimeout(timer);
  }, [active, count, paused]);

  // Con el dedo, en tabletas.
  const touchX = useRef(0);
  const onTouchEnd = (e: React.TouchEvent) => {
    setPaused(false);
    const dx = e.changedTouches[0].clientX - touchX.current;
    if (Math.abs(dx) > 40) setCurrent((active + (dx < 0 ? 1 : count - 1)) % count);
  };

  const item = items[active];
  return (
    <section
      className={`relative -mx-6 touch-pan-y overflow-hidden ${HERO_HEIGHT}`}
      style={HERO_BLEED}
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
      onTouchStart={(e) => {
        touchX.current = e.touches[0].clientX;
        setPaused(true);
      }}
      onTouchEnd={onTouchEnd}
    >
      {items.map((it, i) => {
        // Solo la de ahora y sus vecinas: son imágenes grandes.
        const far = Math.min((i - active + count) % count, (active - i + count) % count) > 1;
        return far ? null : (
          <img
            key={it.id}
            src={it.backdrop_url}
            alt=""
            // Algo por encima del centro: ahí suelen estar las caras.
            className={`absolute inset-0 size-full object-cover object-[50%_28%] transition-opacity duration-1000 ${
              i === active ? "opacity-100" : "opacity-0"
            }`}
          />
        );
      })}
      <div className="absolute inset-0 bg-gradient-to-t from-bg-base from-3% via-bg-base/45 via-30% to-transparent to-65%" />
      <div className="absolute inset-0 bg-gradient-to-r from-bg-base/85 via-bg-base/30 via-45% to-transparent to-70%" />

      <div className="absolute inset-x-0 bottom-0 flex items-end justify-between gap-10 px-12 pb-12">
        <div className="flex min-w-0 max-w-xl flex-col gap-3.5">
          <HeroReason item={item} />
          <h1 className="line-clamp-2 text-balance text-5xl font-semibold tracking-tight text-white drop-shadow-[0_2px_16px_rgba(0,0,0,0.7)] lg:text-6xl">
            <Link to={detailHref(item)}>
              {item.logo_url ? (
                // Caja fija: cada logo trae sus propias medidas y suelto
                // salía unas veces enorme y otras diminuto.
                <img
                  src={item.logo_url}
                  alt={item.title}
                  className="h-28 w-full max-w-md object-contain object-left-bottom lg:h-32"
                />
              ) : (
                item.title
              )}
            </Link>
          </h1>
          <HeroMeta item={item} />
          {item.overview && <p className="line-clamp-2 text-[15px] leading-relaxed text-white/75">{item.overview}</p>}
          <div className="pt-1.5">
            <HeroActions item={item} />
          </div>
        </div>

        {count > 1 && (
          <div className="flex shrink-0 items-end gap-2.5">
            {items.map((it, i) => (
              <button
                key={it.id}
                type="button"
                onClick={() => setCurrent(i)}
                aria-label={it.title}
                aria-current={i === active}
                className={`aspect-[2/3] w-11 cursor-pointer overflow-hidden rounded-md transition duration-300 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/70 lg:w-14 ${
                  i === active ? "ring-2 ring-white" : "opacity-55 hover:opacity-100"
                }`}
              >
                <img src={thumb(it.poster_url, 160) ?? undefined} alt="" className="size-full object-cover" />
              </button>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}
