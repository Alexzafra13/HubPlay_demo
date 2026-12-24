// Portada de Inicio en el móvil: el póster a todo lo ancho, que se desliza con
// el dedo. Empieza por debajo de la barra (muchos llevan el título arriba y
// chocaba con ella) y detrás de ella sigue él mismo desenfocado, así llena
// hasta el borde sin corte. No avanza solo: cambiaría bajo el dedo.

import { useState } from "react";
import { Link } from "react-router";
import type { HomeHeroItem } from "@/api/types";
import { thumb } from "@/utils/imageUrl";
import { HeroActions, HeroMeta, HeroReason } from "./heroParts";
import { detailHref, HERO_BLEED, HERO_SLIDE } from "./heroShared";

// Cortos: el título del póster puede ir pegado arriba o abajo.
const FADE_BOTTOM = "linear-gradient(to top, transparent, black 2.5rem)";
const FADE_TOP = "linear-gradient(to bottom, transparent, black 1rem)";

export function HeroPosters({ items }: { items: HomeHeroItem[] }) {
  const [active, setActive] = useState(0);
  const item = items[active] ?? items[0];

  // Deslizar es cosa del navegador; aquí solo se mira cuál ha quedado.
  const onScroll = (e: React.UIEvent<HTMLElement>) => {
    const row = e.currentTarget;
    if (row.clientWidth > 0) setActive(Math.round(row.scrollLeft / row.clientWidth));
  };

  return (
    <section className="relative -mx-4" style={HERO_BLEED}>
      <div
        onScroll={onScroll}
        className="flex snap-x snap-mandatory overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        style={{ maskImage: FADE_BOTTOM, WebkitMaskImage: FADE_BOTTOM }}
      >
        {items.map((it, i) => (
          <Link
            key={it.id}
            to={detailHref(it)}
            aria-label={it.title}
            className={`relative w-full shrink-0 snap-center snap-always overflow-hidden ${HERO_SLIDE}`}
          >
            <img
              src={thumb(it.poster_url, 160) ?? undefined}
              alt=""
              // Solo la franja de arriba del póster, para que el color case.
              className="absolute inset-x-0 -top-5 h-[calc(var(--topbar-height)_+_5rem)] w-full scale-x-125 object-cover object-top blur-xl"
            />
            {/* Con el móvil tumbado el póster no cabe: el fondo apaisado. */}
            <picture>
              <source media="(orientation: landscape)" srcSet={it.backdrop_url} />
              <img
                src={thumb(it.poster_url, 1080) ?? undefined}
                alt=""
                loading={i < 2 ? "eager" : "lazy"}
                className="absolute inset-x-0 bottom-0 h-[calc(100%_-_var(--topbar-height))] w-full object-cover object-top landscape:h-full"
                style={{ maskImage: FADE_TOP, WebkitMaskImage: FADE_TOP }}
              />
            </picture>
          </Link>
        ))}
      </div>
      <div className="relative -mt-1 flex flex-col items-center gap-1.5 px-6 text-center">
        <HeroReason item={item} />
        <h1 className="line-clamp-1 text-xl font-semibold text-white">{item.title}</h1>
        <HeroMeta item={item} />
        <div className="w-full max-w-sm pt-2.5">
          <HeroActions item={item} />
        </div>
        {items.length > 1 && (
          <div className="flex gap-1.5 pt-2.5" aria-hidden>
            {items.map((it) => (
              <span
                key={it.id}
                className={`h-1.5 rounded-full transition-all duration-300 ${it === item ? "w-5 bg-white" : "w-1.5 bg-white/30"}`}
              />
            ))}
          </div>
        )}
      </div>
    </section>
  );
}
