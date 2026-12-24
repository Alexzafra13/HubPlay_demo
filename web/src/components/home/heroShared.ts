import type { HomeHeroItem } from "@/api/types";

/** La portada sube por detrás de la barra de arriba. */
export const HERO_BLEED = { marginTop: "calc(var(--topbar-height) * -1)" };

/** Alto en el móvil: el póster entero si deja sitio al texto y los botones. */
export const HERO_SLIDE = "h-[calc(var(--topbar-height)_+_clamp(14rem,100svh_-_19rem,150vw))]";

export const detailHref = (item: HomeHeroItem) => `/${item.type === "series" ? "series" : "movies"}/${item.id}`;
