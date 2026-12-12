import { useTranslation } from "react-i18next";
import { useOnlineHome } from "@/api/hooks";
import type { OnlineRailID } from "@/api/types";
import { Skeleton } from "@/components/common";
import { HomeRail } from "@/components/home/HomeRail";
import { OnlineCard } from "./OnlineCard";

const CARD = "w-[140px] shrink-0 sm:w-[160px] md:w-[180px] lg:w-[200px]";

// Tendencias / Nuevos / Lo más visto, desde los catálogos de los
// add-ons (GET /home). Sin add-ons de catálogos no pinta nada.
export function OnlineRails() {
  const { t } = useTranslation();
  const { data, isLoading, isError } = useOnlineHome();

  const titles: Record<OnlineRailID, string> = {
    trending: t("online.railTrending", { defaultValue: "Tendencias" }),
    new: t("online.railNew", { defaultValue: "Nuevos" }),
    top: t("online.railTop", { defaultValue: "Lo más visto" }),
  };

  if (isError) return null;
  if (isLoading) {
    return (
      <HomeRail title={titles.trending}>
        {Array.from({ length: 7 }, (_, i) => (
          <div key={i} className={CARD}>
            <Skeleton variant="rectangular" className="aspect-[2/3] w-full rounded-lg" />
          </div>
        ))}
      </HomeRail>
    );
  }
  return (
    <>
      {(data ?? []).map((rail) => (
        <HomeRail key={rail.id} title={titles[rail.id]}>
          {rail.items.map((it) => (
            <div key={it.id} className={CARD}>
              <OnlineCard title={it} />
            </div>
          ))}
        </HomeRail>
      ))}
    </>
  );
}
