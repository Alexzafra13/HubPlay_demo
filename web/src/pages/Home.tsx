// Home — the configurable home page.
//
// Hero is a discovery surface: New / Trending / Recommended for you,
// curated by `HeroBanner`. Continue Watching sits in its own rail
// below — having it in the hero too just duplicates the experience.
// The rails are rendered from the user's saved home layout fetched
// via /me/home/layout, which also tells us which library-scoped
// "Latest in <Library>" rails to mount and what title to show. New
// libraries are reconciled in server-side (always visible by
// default) so the home page never goes empty after a fresh install.
//
// Each rail owns its own data fetch + skeleton + empty-state, so
// this page only orchestrates ordering. Adding a new rail type later
// is a one-line case in `renderSection`.

import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import {
  useHomeLayout,
  useHomeRecommended,
  useHomeTrending,
  useLatestItems,
  useOnlineHome,
} from "@/api/hooks";
import type { HomeSection } from "@/api/types";
import { OnlineListSection, OnlineRailSection } from "@/components/online";
import { mergeHomeSections } from "@/components/home/homeSections";
import {
  ContinueWatchingRail,
  HeroBanner,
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
  // Hero candidates — kept on this page (not a rail) because the
  // hero is the page's "front door": we always want to surface
  // SOMETHING above the fold even on a fresh install with no
  // continue-watching state. Using continue + latest gives both a
  // returning user (their last show) and a cold-start user (a
  // freshly added title) a sensible default.
  const latestItems = useLatestItems();
  const trending = useHomeTrending();
  const recommended = useHomeRecommended();

  const layout = useHomeLayout();
  const onlineHome = useOnlineHome();

  // Hero builds reason copy via i18n at render time. Keeping the
  // formatters here (vs inside HeroBanner) leaves the component
  // i18n-pluggable and lets tests inject pure-string versions.
  const buildNewReason = useCallback(
    (year: number | null | undefined): string | undefined => {
      if (year == null) return t("home.heroReasonNewFallback");
      return t("home.heroReasonNew", { year });
    },
    [t],
  );
  const buildRecommendedReason = useCallback(
    (genres: string[]): string | undefined => {
      if (!genres || genres.length === 0) return undefined;
      if (genres.length === 1) {
        return t("home.heroReasonRecommendedSingle", { genre: genres[0] });
      }
      return t("home.heroReasonRecommendedPair", {
        first: genres[0],
        second: genres[1],
      });
    },
    [t],
  );

  const heroLoading =
    latestItems.isLoading && trending.isLoading && recommended.isLoading;
  const heroEmpty =
    (latestItems.data?.length ?? 0) === 0 &&
    (trending.data?.length ?? 0) === 0 &&
    (recommended.data?.length ?? 0) === 0;
  const fatalError =
    layout.isError &&
    latestItems.isError &&
    trending.isError &&
    recommended.isError &&
    heroEmpty;

  if (fatalError) {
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
            void latestItems.refetch();
            void trending.refetch();
            void recommended.refetch();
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
        {heroLoading ? (
          <div
            className="relative -mx-4 md:-mx-6 h-[70vh] min-h-[450px] max-h-[750px] bg-bg-base animate-pulse"
            style={{ marginTop: "calc(var(--topbar-height) * -1)" }}
          />
        ) : (
          <HeroBanner
            latest={latestItems.data ?? []}
            trending={trending.data ?? []}
            recommended={recommended.data ?? []}
            buildNewReason={buildNewReason}
            buildRecommendedReason={buildRecommendedReason}
          />
        )}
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
