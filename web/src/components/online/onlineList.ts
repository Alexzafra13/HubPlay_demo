import { useTranslation } from "react-i18next";
import type { OnlineList, OnlineListRef } from "@/api/types";

export function onlineListHref(l: OnlineListRef): string {
  return `/online/list/${encodeURIComponent(l.addon)}/${encodeURIComponent(l.type)}/${encodeURIComponent(l.id)}`;
}

// "Netflix · Películas": los add-ons suelen dar el mismo nombre a la
// lista de películas y a la de series.
export function useListTitle(l: Pick<OnlineList, "name" | "type">): string {
  const { t } = useTranslation();
  const type =
    l.type === "series"
      ? t("online.typeSeries", { defaultValue: "Series" })
      : t("online.typeMovie", { defaultValue: "Películas" });
  return t("online.listTitle", { name: l.name, type, defaultValue: `${l.name} · ${type}` });
}
