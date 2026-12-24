import type { HomeHeroItem } from "@/api/types";

/** La portada sube por detrás de la barra de arriba. */
export const HERO_BLEED = { marginTop: "calc(var(--topbar-height) * -1)" };

/** Tarjeta del móvil; en apaisado manda la altura. */
export const HERO_POSTER = "w-[min(64vw,38vh)] shrink-0 aspect-[2/3] rounded-(--radius-lg)";

export const detailHref = (item: HomeHeroItem) => `/${item.type === "series" ? "series" : "movies"}/${item.id}`;
