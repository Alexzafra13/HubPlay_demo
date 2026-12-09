import type { ReactNode } from "react";
import type {
  HomeRecommendedItem,
  HomeTrendingItem,
  MediaItem,
} from "@/api/types";
import type { TFunction } from "i18next";

const MAX_SLOTS = 5;

type HeroTag = "new" | "trending" | "recommended";

export interface HeroSlot {
  key: string;
  tag: HeroTag;
  item: MediaItem;
  // Optional contextual line the slide renders under the title:
  //   - "new"        → "Estreno {{year}}"
  //   - "recommended"→ "Porque te gusta {{genre}}"
  // `trending` slides don't carry one (the tag chip alone is the cue).
  reason?: string;
}

export interface HeroBannerProps {
  latest: MediaItem[];
  trending: HomeTrendingItem[];
  recommended: HomeRecommendedItem[];
  // Reason copy is built upstream so the component stays
  // i18n-pluggable — Home.tsx passes the formatter once.
  buildNewReason: (year: number | null | undefined) => string | undefined;
  buildRecommendedReason: (genres: string[]) => string | undefined;
}

// ─── Slot selection ─────────────────────────────────────────────────────────

function seriesKey(item: MediaItem): string {
  return item.series_id ?? item.id;
}

function hasUsableBackdrop(item: MediaItem): boolean {
  // Episodes lean on season/series backdrops because the episode's own
  // backdrop_url is usually the still (a small landscape thumb that
  // looks awful at hero size). Movies / series have their proper
  // backdrop_url. The selector matches what `pickBackdrop` uses below
  // so we never let through a slide that would render with a broken
  // or low-quality background.
  if (item.type === "episode") {
    return Boolean(
      item.season_backdrop_url || item.series_backdrop_url || item.backdrop_url,
    );
  }
  return Boolean(item.backdrop_url);
}

// Adapter: HomeTrendingItem / HomeRecommendedItem don't carry the full
// MediaItem surface (no premiere_date, no series_id, etc.) but the
// fields the hero actually renders — title, year, posters, overview —
// are all present and use the same names. Coercing them to a partial
// MediaItem keeps the rendering pipeline single-shape.
function trendingToMediaItem(t: HomeTrendingItem): MediaItem {
  return {
    id: t.id,
    type: t.type as MediaItem["type"],
    title: t.title,
    original_title: null,
    year: t.year ?? null,
    overview: t.overview ?? null,
    tagline: null,
    genres: t.genres ?? [],
    community_rating: t.community_rating ?? null,
    content_rating: null,
    duration_ticks: null,
    premiere_date: null,
    poster_url: t.poster_url ?? null,
    backdrop_url: t.backdrop_url ?? null,
    logo_url: t.logo_url ?? null,
    poster_color: t.poster_color,
    poster_color_muted: t.poster_color_muted,
    poster_blurhash: t.poster_blurhash,
    parent_id: null,
    series_id: null,
    season_number: null,
    episode_number: null,
    path: null,
  };
}

function recommendedToMediaItem(r: HomeRecommendedItem): MediaItem {
  return {
    id: r.id,
    type: r.type,
    title: r.title,
    original_title: null,
    year: r.year ?? null,
    overview: r.overview ?? null,
    tagline: null,
    genres: r.genres ?? [],
    community_rating: r.community_rating ?? null,
    content_rating: null,
    duration_ticks: null,
    premiere_date: null,
    poster_url: r.poster_url ?? null,
    backdrop_url: r.backdrop_url ?? null,
    logo_url: r.logo_url ?? null,
    poster_color: r.poster_color,
    poster_color_muted: r.poster_color_muted,
    poster_blurhash: r.poster_blurhash,
    parent_id: null,
    series_id: null,
    season_number: null,
    episode_number: null,
    path: null,
  };
}

export function buildSlots({
  latest,
  trending,
  recommended,
  buildNewReason,
  buildRecommendedReason,
}: HeroBannerProps): HeroSlot[] {
  const slots: HeroSlot[] = [];
  const usedSeries = new Set<string>();
  const currentYear = new Date().getFullYear();

  // Tier 1 — "New on HubPlay": filter latest to items added this
  // calendar year so the slide can confidently say "Estreno 2026"
  // without lying about an item from 2014. If no item in `latest`
  // matches the current year, fall back to the freshest one — the
  // user just sees "Recientes" copy and the discovery story still
  // holds.
  const thisYearOnly = latest.filter((i) => i.year === currentYear);
  const newPool = thisYearOnly.length > 0 ? thisYearOnly : latest;
  for (const item of newPool) {
    if (slots.length >= MAX_SLOTS) break;
    if (item.type === "episode") continue;
    if (!hasUsableBackdrop(item)) continue;
    const k = seriesKey(item);
    if (usedSeries.has(k)) continue;
    usedSeries.add(k);
    slots.push({
      key: `new-${item.id}`,
      tag: "new",
      item,
      reason: buildNewReason(item.year),
    });
  }

  // Tier 2 — Trending. Server-wide rail; the same item can also be
  // a recent add, so dedupe by series key against everything chosen
  // so far. Episodes from trending get rolled up to their series at
  // the SQL level (HomeRepository.Trending), so we never see a bare
  // episode here — but the dedupe guard keeps that contract robust.
  for (const t of trending) {
    if (slots.length >= MAX_SLOTS) break;
    const item = trendingToMediaItem(t);
    if (!hasUsableBackdrop(item)) continue;
    const k = seriesKey(item);
    if (usedSeries.has(k)) continue;
    usedSeries.add(k);
    slots.push({ key: `trending-${item.id}`, tag: "trending", item });
  }

  // Tier 3 — Recommended. Carries `recommended_because.genres` for the
  // honest "Porque te gusta {{X}}" subtitle. Cold-start users get an
  // empty list here; their hero just shows fewer slides, which is the
  // right behaviour (we don't pad with random picks).
  for (const r of recommended) {
    if (slots.length >= MAX_SLOTS) break;
    const item = recommendedToMediaItem(r);
    if (!hasUsableBackdrop(item)) continue;
    const k = seriesKey(item);
    if (usedSeries.has(k)) continue;
    usedSeries.add(k);
    slots.push({
      key: `recommended-${item.id}`,
      tag: "recommended",
      item,
      reason: buildRecommendedReason(r.recommended_because.genres),
    });
  }

  return slots;
}

// ─── Per-item helpers ───────────────────────────────────────────────────────

export function pickBackdrop(item: MediaItem): string | null {
  if (item.type === "episode") {
    return (
      item.season_backdrop_url ??
      item.series_backdrop_url ??
      item.backdrop_url ??
      null
    );
  }
  return item.backdrop_url ?? null;
}

export function pickPoster(item: MediaItem): string | null {
  // Used by the 2-col episode layout. Prefer the season's primary
  // (the artwork the user sees when entering the season page) and
  // fall back to the series poster when the season has none.
  if (item.type === "episode") {
    return (
      item.season_poster_url ??
      item.series_poster_url ??
      item.poster_url ??
      null
    );
  }
  return item.poster_url ?? null;
}

export function pickLogo(item: MediaItem): string | null {
  if (item.type === "episode") {
    // For episodes, the SERIES logo is the recognisable one; the
    // episode itself rarely has a logo. Movies use their own.
    return item.series_logo_url ?? item.logo_url ?? null;
  }
  return item.logo_url ?? null;
}

export function detailHrefFor(item: MediaItem): string {
  if (item.type === "series") return `/series/${item.id}`;
  if (item.type === "episode") {
    // Detail link from a hero episode slide should land on the SERIES
    // page (not the bare episode) so the user sees the seasons grid.
    // Falls back to the episode's own item route if for some reason
    // we don't know the series id.
    return item.series_id ? `/series/${item.series_id}` : `/items/${item.id}`;
  }
  return `/movies/${item.id}`;
}

export function playHrefFor(item: MediaItem): string {
  // Episodes deep-link directly to the episode's item route with
  // ?play=1; the detail page picks that up and launches the overlay.
  // Movies / series go through their own detail surface (series
  // resolves via useResumeTarget to the right next episode).
  if (item.type === "episode") return `/items/${item.id}?play=1`;
  return `${detailHrefFor(item)}?play=1`;
}

export function tagLabel(tag: HeroTag, t: (k: string) => string): string {
  switch (tag) {
    case "new":
      return t("home.heroTagNew");
    case "trending":
      return t("home.heroTagTrending");
    case "recommended":
      return t("home.heroTagRecommended");
  }
}

// Episode badge "T1 · E3" / "S1 · E3", null for non-episodes or rows
// without coordinates. Returned plain text so callers can pick the
// surrounding chip styling.
export function episodeBadge(item: MediaItem, t: TFunction): string | null {
  if (item.type !== "episode") return null;
  if (item.season_number == null || item.episode_number == null) return null;
  return t("home.heroEpisodeBadge", {
    season: item.season_number,
    episode: item.episode_number,
  });
}

// ─── Rendering ──────────────────────────────────────────────────────────────

export interface MetaPart {
  key: string;
  node: ReactNode;
}

export function buildMetaParts(item: MediaItem, hideYear: boolean): MetaPart[] {
  const parts: MetaPart[] = [];
  if (
    !hideYear &&
    item.year != null &&
    !item.title.includes(String(item.year))
  ) {
    parts.push({
      key: "year",
      node: <span className="font-medium text-white/90">{item.year}</span>,
    });
  }
  if (item.community_rating != null) {
    parts.push({
      key: "rating",
      node: (
        <span className="flex items-center gap-1 text-white/90">
          <svg
            className="size-3.5 text-warning"
            viewBox="0 0 24 24"
            fill="currentColor"
          >
            <path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z" />
          </svg>
          {item.community_rating.toFixed(1)}
        </span>
      ),
    });
  }
  if (item.content_rating) {
    parts.push({
      key: "content",
      node: (
        <span className="rounded border border-white/30 px-1.5 py-0.5 text-[11px] font-medium text-white/80">
          {item.content_rating}
        </span>
      ),
    });
  }
  item.genres?.slice(0, 3).forEach((genre) =>
    parts.push({
      key: `genre-${genre}`,
      node: <span className="text-white/60">{genre}</span>,
    }),
  );
  return parts;
}
