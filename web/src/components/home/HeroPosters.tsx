// Portada de Inicio en el móvil: el póster entero, como tarjeta por debajo de
// la barra, y los de al lado asomando para deslizar. El título ya va dibujado
// en el póster, así que debajo solo va en pequeño. No avanza solo: cambiaría
// bajo el dedo.

import { useState } from "react";
import { Link } from "react-router";
import type { HomeHeroItem } from "@/api/types";
import { thumb } from "@/utils/imageUrl";
import { HeroActions, HeroMeta, HeroReason } from "./heroParts";
import { detailHref, HERO_BLEED, HERO_POSTER } from "./heroShared";

export function HeroPosters({ items }: { items: HomeHeroItem[] }) {
  const [active, setActive] = useState(0);
  const item = items[active] ?? items[0];

  // El centrado es del navegador; aquí solo se mira cuál ha quedado en medio.
  const onScroll = (e: React.UIEvent<HTMLElement>) => {
    const row = e.currentTarget;
    const steps = row.scrollWidth - row.clientWidth;
    if (steps > 0) setActive(Math.round((row.scrollLeft / steps) * (items.length - 1)));
  };

  return (
    <section
      className="relative -mx-4 pt-[calc(var(--topbar-height)_+_0.75rem)] transition-colors duration-700"
      style={{ ...HERO_BLEED, backgroundColor: item.poster_color_muted ?? item.poster_color }}
    >
      <div className="absolute inset-0 bg-gradient-to-b from-bg-base/20 to-bg-base to-85%" />
      <div
        onScroll={onScroll}
        className="relative flex snap-x snap-mandatory gap-4 overflow-x-auto pb-8 px-[calc(50%_-_min(64vw,38vh)/2)] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      >
        {items.map((it, i) => (
          <Link
            key={it.id}
            to={detailHref(it)}
            aria-label={it.title}
            className={`${HERO_POSTER} snap-center snap-always overflow-hidden bg-bg-elevated shadow-xl shadow-black/40 transition duration-300 ${
              it === item ? "" : "scale-95 opacity-50"
            }`}
          >
            <img
              src={thumb(it.poster_url, 720) ?? undefined}
              alt=""
              loading={i < 2 ? "eager" : "lazy"}
              className="size-full object-cover"
            />
          </Link>
        ))}
      </div>
      <div className="relative flex flex-col items-center gap-1.5 -mt-3 px-6 text-center">
        <HeroReason item={item} />
        <h1 className="line-clamp-1 text-xl font-semibold text-white">{item.title}</h1>
        <HeroMeta item={item} />
        <div className="w-full max-w-sm pt-3">
          <HeroActions item={item} />
        </div>
      </div>
    </section>
  );
}
