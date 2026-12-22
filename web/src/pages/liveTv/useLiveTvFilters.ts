import { useCallback, useEffect } from "react";
import { useSearchParams } from "react-router";
import type { CategoryFilter, ViewTab } from "@/components/livetv";

// Map from legacy ?tab values (pre 2026-05-08, when Live TV had 4
// tabs: Now / Discover / Guide / Favorites) onto the current 2-tab
// vocabulary. Sidebar links and any bookmarks from before the redesign
// route through here on first land so users don't hit a dead URL.
const LEGACY_TAB_MAP: Record<string, ViewTab> = {
  now: "inicio",
  guide: "inicio",
  discover: "explorar",
  favorites: "explorar",
};

function normalizeViewTab(raw: string | null): ViewTab {
  if (raw === "inicio" || raw === "explorar") return raw;
  if (raw && LEGACY_TAB_MAP[raw]) return LEGACY_TAB_MAP[raw];
  return "inicio";
}

/** Pestaña y filtros de la página: viven en la URL. */
export function useLiveTvFilters() {
  // The page's filter state lives in `?tab&cat&q=fav=` so deep-links
  // survive a refresh, the browser Back button works as the user
  // expects, and links are shareable. Defaults are the canonical empty
  // state and are kept out of the URL (we delete the param) so the bar
  // stays tidy when the user is on Inicio/Todos/no-search.
  const [searchParams, setSearchParams] = useSearchParams();
  const tab = normalizeViewTab(searchParams.get("tab"));
  const category = (searchParams.get("cat") as CategoryFilter) ?? "all";
  const search = searchParams.get("q") ?? "";
  const favoritesOnly = searchParams.get("fav") === "1";

  const updateParam = useCallback(
    (key: string, value: string, defaultValue: string) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          if (value === defaultValue || value === "") next.delete(key);
          else next.set(key, value);
          return next;
        },
        { replace: true },
      );
    },
    [setSearchParams],
  );
  const setCategory = useCallback(
    (next: CategoryFilter) => updateParam("cat", next, "all"),
    [updateParam],
  );
  // tab / search / favouritesOnly are mirrored to the URL by callers
  // outside this page (the global TopBar SearchBar mirrors `?q=`,
  // the MainNav dropdown links to `/live-tv?tab=…&fav=1`). Reading
  // them as URL state keeps this page passive — it just renders
  // whichever combination the URL describes.

  // Migrate legacy `?tab=now|guide|discover|favorites` URLs (sidebar
  // links and bookmarks pre-2026-05-08) onto the new 2-tab vocabulary.
  // Runs once on mount; subsequent navigations land directly on the
  // new param names. We rewrite via `setSearchParams({replace})` so
  // the user's history isn't polluted with an extra entry.
  useEffect(() => {
    const raw = searchParams.get("tab");
    if (!raw) return;
    const migrated = LEGACY_TAB_MAP[raw];
    if (!migrated) return;
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (migrated === "inicio") next.delete("tab");
        else next.set("tab", migrated);
        // `?sort=` was an artefact of the old "Ahora" tab — drop it.
        next.delete("sort");
        return next;
      },
      { replace: true },
    );
  }, [searchParams, setSearchParams]);

  return { tab, category, search, favoritesOnly, setCategory };
}
