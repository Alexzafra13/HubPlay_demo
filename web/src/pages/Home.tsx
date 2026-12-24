// Home — the configurable home page.
//
// Arriba, la portada (`HeroBanner`): títulos que el usuario no ha
// empezado, elegidos por el servidor. "Seguir viendo" tiene su propia
// fila debajo.
// The rails are rendered from the user's saved home layout fetched
// via /me/home/layout, which also tells us which library-scoped
// "Latest in <Library>" rails to mount and what title to show. New
// libraries are reconciled in server-side (always visible by
// default) so the home page never goes empty after a fresh install.
//
// Each rail owns its own data fetch + skeleton + empty-state, so
// this page only orchestrates ordering. Adding a new rail type later
// is a one-line case in `renderSection`.

import { useTranslation } from "react-i18next";
import {
  useHomeHero,
  useHomeLayout,
  useOnlineHome,
} from "@/api/hooks";
import type { HomeSection } from "@/api/types";
import { OnlineListSection, OnlineRailSection } from "@/components/online";
import { mergeHomeSections } from "@/components/home/homeSections";
import {
  ContinueWatchingRail,
  HeroBanner,
  HeroSkeleton,
  LatestInLibraryRail,
  LiveNowRail,
  NextUpRail,
  PeerRecentRail,
  PeerContinueWatchingRail,
  TrendingRail,
  BecauseYouWatchedRail,
  RecommendedRail,
  CollectionsRail,
  FavoriteChannelsRail,
} from "@/components/home";

// ─── Layout-driven section dispatch ───────────────────────────────────────

function renderSection(s: HomeSection) {
  if (!s.visible || s.unavailable) return null;
  switch (s.type) {
    case "because_you_watched":
      return <BecauseYouWatchedRail />;
    case "recommended":
      return <RecommendedRail />;
    case "collections":
      return <CollectionsRail />;
    case "favorite_channels":
      return <FavoriteChannelsRail />;
    case "peer_continue_watching":
      return <PeerContinueWatchingRail />;
    case "peer_recent":
      return <PeerRecentRail />;
    case "online_rail":
      return s.key ? <OnlineRailSection id={s.key} /> : null;
    case "online_list":
      return s.key ? <OnlineListSection listKey={s.key} /> : null;
    case "continue_watching":
      return <ContinueWatchingRail />;
    case "next_up":
      return <NextUpRail />;
    case "trending":
      return <TrendingRail />;
    case "live_now":
      return <LiveNowRail />;
    case "latest_in_library":
      if (!s.library_id) return null;
      return (
        <LatestInLibraryRail
          libraryId={s.library_id}
          libraryName={s.library_name ?? ""}
        />
      );
    default:
      return null;
  }
}

// ─── Home Page ────────────────────────────────────────────────────────────

export default function Home() {
  const { t } = useTranslation();
  const hero = useHomeHero();
  const layout = useHomeLayout();
  const onlineHome = useOnlineHome();

  if (layout.isError && hero.isError) {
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
            void layout.refetch();
          }}
          className="rounded-lg bg-white/10 px-5 py-2 text-sm font-medium text-white hover:bg-white/20 transition-colors"
        >
          {t("common.retry")}
        </button>
      </div>
    );
  }

  // Lo guardado más las filas online que hay ahora (add-ons, TMDb).
  const sections = mergeHomeSections(layout.data?.sections ?? [], onlineHome.data);

  return (
    <div className="flex flex-col gap-10 bg-bg-base min-h-viewport -mx-4 -mb-4 md:-mx-6 md:-mb-6">
      <div className="mx-4 md:mx-6">
        {hero.isLoading ? <HeroSkeleton /> : <HeroBanner items={hero.data ?? []} />}
      </div>

      {/* Una fila sin nada se pinta vacía: sin hueco del gap. */}
      <div className="flex flex-col gap-10 px-4 pb-12 md:px-12 [&>*:empty]:hidden">
        {sections.map((s) => {
          const node = renderSection(s);
          if (!node) return null;
          return <div key={s.id}>{node}</div>;
        })}
      </div>
    </div>
  );
}
