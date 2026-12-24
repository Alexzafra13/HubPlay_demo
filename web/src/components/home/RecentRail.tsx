import { useTranslation } from "react-i18next";
import { useLatestTitles } from "@/api/hooks";
import { PosterRail } from "./PosterRail";

/** Lo último de todas las bibliotecas; cada serie, una vez. */
export function RecentRail() {
  const { t } = useTranslation();
  const { data, isLoading } = useLatestTitles();
  return <PosterRail title={t("home.recent")} items={data ?? []} isLoading={isLoading} />;
}
