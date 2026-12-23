import { useTranslation } from "react-i18next";
import type { OnlineList, OnlineRailID, OnlineListRef } from "@/api/types";

export function onlineListHref(l: OnlineListRef): string {
  return `/online/list/${encodeURIComponent(l.addon)}/${encodeURIComponent(l.type)}/${encodeURIComponent(l.id)}`;
}

// "Netflix · Películas": los add-ons suelen dar el mismo nombre a la
// lista de películas y a la de series.
export function useListTitle(l: Pick<OnlineList, "name" | "type"> & { addon?: string }): string {
  const { t } = useTranslation();
  // Las de TMDb ya dicen qué son ("Popular en Netflix", "En cines") y
  // mezclan películas y series.
  if (l.addon === "tmdb" || l.type === "all") return l.name;
  const type =
    l.type === "series"
      ? t("online.typeSeries", { defaultValue: "Series" })
      : t("online.typeMovie", { defaultValue: "Películas" });
  return t("online.listTitle", { name: l.name, type, defaultValue: `${l.name} · ${type}` });
}

/** El título de una fila de los catálogos (trending | new | top). */
export function useRailTitle(id: string): string {
  const { t } = useTranslation();
  const titles: Record<OnlineRailID, string> = {
    trending: t("online.railTrending", { defaultValue: "Tendencias" }),
    new: t("online.railNew", { defaultValue: "Nuevos" }),
    top: t("online.railTop", { defaultValue: "Lo más visto" }),
  };
  return titles[id as OnlineRailID] ?? id;
}
