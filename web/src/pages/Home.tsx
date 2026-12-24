// Home — the configurable home page.
//
// Arriba, la portada (`HeroBanner`): títulos que el usuario no ha
// empezado, elegidos por el servidor. "Seguir viendo" tiene su propia
// fila debajo.
// Las filas (pocas, ver homeRows.ts) salen en el orden de la persona, que se
// cambia en Ajustes. Cada una pide lo suyo y, sin nada que enseñar, no se
// pinta: aquí solo se ordenan.

import { useTranslation } from "react-i18next";
import { useHomeHero } from "@/api/hooks";
import { AddonListRow, CinemaRow, PlatformsRow, TrendingRow } from "@/components/online";
import type { HomeRow } from "@/components/home/homeRows";
import {
  ContinueWatchingRail,
  HeroBanner,
  HeroSkeleton,
  LiveNowRail,
  PeerRecentRail,
  RecentRail,
  RecommendedRail,
  useHomeRows,
} from "@/components/home";

function renderRow({ id }: HomeRow) {
  switch (id) {
    case "continue":
      return <ContinueWatchingRail />;
    case "live":
      return <LiveNowRail />;
    case "recent":
      return <RecentRail />;
    case "recommended":
      return <RecommendedRail />;
    case "trending":
      return <TrendingRow />;
    case "cinema":
      return <CinemaRow />;
    case "platforms":
      return <PlatformsRow />;
    case "friends":
      return <PeerRecentRail />;
    default:
      return <AddonListRow id={id.slice("list:".length)} />;
  }
}

// ─── Home Page ────────────────────────────────────────────────────────────

export default function Home() {
  const { t } = useTranslation();
  const hero = useHomeHero();
  const { rows, isError, refetch } = useHomeRows();

  if (isError && hero.isError) {
    return (
      <div className="flex flex-col items-center justify-center gap-4 py-32 text-center">
        <svg
          className="size-12 text-white/20"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth={1.5}
        >
          <path d="M12 9v3.75m9-.75a9 9 0 11-18 0 9 9 0 0118 0zm-9 3.75h.008v.008H12v-.008z" />
        </svg>
        <p className="text-white/50">{t("home.failedToLoad")}</p>
        <button
          type="button"
          onClick={() => {
            void hero.refetch();
            void refetch();
          }}
          className="rounded-lg bg-white/10 px-5 py-2 text-sm font-medium text-white hover:bg-white/20 transition-colors"
        >
          {t("common.retry")}
        </button>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-10 bg-bg-base min-h-viewport -mx-4 -mb-4 md:-mx-6 md:-mb-6">
      <div className="mx-4 md:mx-6">
        {hero.isLoading ? <HeroSkeleton /> : <HeroBanner items={hero.data ?? []} />}
      </div>

      {/* Una fila sin nada se pinta vacía: sin hueco del gap. */}
      <div className="flex flex-col gap-10 px-4 pb-12 md:px-12 [&>*:empty]:hidden">
        {rows?.filter((r) => r.visible).map((r) => <div key={r.id}>{renderRow(r)}</div>)}
      </div>
    </div>
  );
}
