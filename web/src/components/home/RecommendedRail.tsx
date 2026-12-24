import { useTranslation } from "react-i18next";
import { useHomeRecommended, useHomeTrending } from "@/api/hooks";
import { toMediaItem } from "@/api/mediaItem";
import { PosterRail } from "./PosterRail";

/** Lo que encaja con lo que ve la persona; sin historial todavía, lo más
 *  visto en el servidor esta semana. */
export function RecommendedRail() {
  const { t } = useTranslation();
  const mine = useHomeRecommended();
  const cold = mine.data?.length === 0;
  const popular = useHomeTrending({ enabled: cold });
  return (
    <PosterRail
      title={cold ? t("home.trending") : t("home.recommendedForYou")}
      items={((cold ? popular.data : mine.data) ?? []).map(toMediaItem)}
      isLoading={mine.isLoading || popular.isLoading}
    />
  );
}
