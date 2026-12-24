// Lo que la portada de Inicio dice de cada título; igual en móvil y PC.

import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import type { HomeHeroItem } from "@/api/types";
import { HubGlass } from "@/components/liquid-glass/HubGlass";
import { detailHref } from "./heroShared";

/** Por qué sale: una línea de texto, sin adornos. */
export function HeroReason({ item }: { item: HomeHeroItem }) {
  const { t } = useTranslation();
  const genres = item.reason.genres ?? [];
  const text =
    item.reason.kind !== "recommended"
      ? t(`home.heroReason.${item.reason.kind}`)
      : genres.length > 1
        ? t("home.heroReason.genres", { first: genres[0], second: genres[1] })
        : t("home.heroReason.genre", { genre: genres[0] });
  return <p className="text-sm font-medium text-white/75">{text}</p>;
}

/** Año, nota, edad y géneros; sin los que ya dice el motivo. */
export function HeroMeta({ item }: { item: HomeHeroItem }) {
  const genres = (item.genres ?? []).filter((g) => !item.reason.genres?.includes(g)).slice(0, 2);
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-white/75">
      {item.year != null && <span>{item.year}</span>}
      {item.community_rating != null && item.community_rating > 0 && (
        <span className="flex items-center gap-1">
          <svg className="size-3.5 text-warning" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
            <path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z" />
          </svg>
          {item.community_rating.toFixed(1)}
        </span>
      )}
      {item.content_rating && (
        <span className="rounded border border-white/30 px-1.5 text-xs leading-5">{item.content_rating}</span>
      )}
      {genres.length > 0 && <span>{genres.join(", ")}</span>}
    </div>
  );
}

const BUTTON =
  "relative inline-flex h-12 flex-1 items-center justify-center gap-2 rounded-full px-6 text-[15px] font-semibold whitespace-nowrap focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/70 md:h-11 md:flex-none";

export function HeroActions({ item }: { item: HomeHeroItem }) {
  const { t } = useTranslation();
  return (
    <div className="flex items-center gap-3">
      <Link to={`${detailHref(item)}?play=1`} className={`${BUTTON} bg-white text-black hover:bg-white/90`}>
        <svg className="size-5 shrink-0" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
          <path d="M8 5v14l11-7z" />
        </svg>
        {t("common.play")}
      </Link>
      <Link to={detailHref(item)} data-glass-host="" className={`${BUTTON} border border-white/20 bg-white/10 text-white`}>
        <HubGlass tint={0.3} />
        <span>{t("home.viewDetails")}</span>
      </Link>
    </div>
  );
}
