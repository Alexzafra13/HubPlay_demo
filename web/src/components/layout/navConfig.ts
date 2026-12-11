import {
  Home as HomeIcon,
  Film,
  Tv,
  Radio,
  Library as LibraryIcon,
  Users,
  LayoutGrid,
  Sparkles,
  CalendarDays,
  Compass,
  Star,
  type LucideIcon,
} from "lucide-react";

// navConfig — single source of truth for the topbar nav. The render
// layer (MainNav on desktop, MobileTabBar on mobile) consumes this
// shape; adding/removing a section or dropdown link only requires a
// change here. Per-section gating (e.g. peers admin-only) is left to
// the consumer because it depends on auth state.

export type NavGroup = {
  /** i18n key for the column header inside the dropdown panel. */
  labelKey: string;
  links: NavLink[];
};

type NavLink = {
  /** i18n key for the link's visible label. */
  labelKey: string;
  /** Absolute path or full search-string-bearing path. */
  to: string;
  /** Icono de la fila en la columna principal del desplegable. */
  icon?: LucideIcon;
};

export type NavItem =
  | {
      kind: "link";
      id: string;
      to: string;
      labelKey: string;
      icon: LucideIcon;
      end?: boolean;
    }
  | {
      kind: "menu";
      id: string;
      to: string;
      labelKey: string;
      icon: LucideIcon;
      groups: NavGroup[];
    };

// Los géneros no van aquí: el desplegable usa los del catálogo
// (`/items/genres`), en el idioma de los metadatos. Una lista fija en
// inglés ("Action") no filtraba nada con metadatos en español.

// LiveTV categories use the same `cat=` token the page already
// understands (see CategoryFilter in LiveTV.tsx). Keep this list in
// sync with that union if it grows.
const LIVETV_CATEGORIES: NavLink[] = [
  { labelKey: "navMenu.live.general", to: "/live-tv?cat=general" },
  { labelKey: "navMenu.live.news", to: "/live-tv?cat=news" },
  { labelKey: "navMenu.live.sports", to: "/live-tv?cat=sports" },
  { labelKey: "navMenu.live.movies", to: "/live-tv?cat=movies" },
  { labelKey: "navMenu.live.music", to: "/live-tv?cat=music" },
  { labelKey: "navMenu.live.kids", to: "/live-tv?cat=kids" },
  { labelKey: "navMenu.live.documentaries", to: "/live-tv?cat=documentaries" },
  { labelKey: "navMenu.live.international", to: "/live-tv?cat=international" },
];

// MAIN_NAV — the desktop center bar (and mobile drawer). Items render
// in declared order. `to` on a "menu" item is the route the user
// lands on when they click the trigger label itself (vs. a link
// inside the dropdown).
export const MAIN_NAV: NavItem[] = [
  {
    kind: "link",
    id: "home",
    to: "/",
    end: true,
    labelKey: "nav.home",
    icon: HomeIcon,
  },
  {
    kind: "menu",
    id: "movies",
    to: "/movies",
    labelKey: "nav.movies",
    icon: Film,
    groups: [
      {
        labelKey: "navMenu.explore",
        links: [
          { labelKey: "navMenu.movies.all", to: "/movies", icon: LayoutGrid },
          { labelKey: "navMenu.movies.recentlyAdded", to: "/movies?sort=added", icon: Sparkles },
          { labelKey: "navMenu.movies.byYear", to: "/movies?sort=year", icon: CalendarDays },
        ],
      },
    ],
  },
  {
    kind: "menu",
    id: "series",
    to: "/series",
    labelKey: "nav.series",
    icon: Tv,
    groups: [
      {
        labelKey: "navMenu.explore",
        links: [
          { labelKey: "navMenu.series.all", to: "/series", icon: LayoutGrid },
          { labelKey: "navMenu.series.recentlyAdded", to: "/series?sort=added", icon: Sparkles },
          { labelKey: "navMenu.series.byYear", to: "/series?sort=year", icon: CalendarDays },
        ],
      },
    ],
  },
  {
    kind: "menu",
    id: "live-tv",
    to: "/live-tv",
    labelKey: "nav.liveTV",
    icon: Radio,
    groups: [
      {
        labelKey: "navMenu.views",
        links: [
          { labelKey: "navMenu.live.inicio", to: "/live-tv", icon: HomeIcon },
          { labelKey: "navMenu.live.explorar", to: "/live-tv?tab=explorar", icon: Compass },
          { labelKey: "navMenu.live.favorites", to: "/live-tv?tab=explorar&fav=1", icon: Star },
        ],
      },
      {
        labelKey: "navMenu.categories",
        links: LIVETV_CATEGORIES,
      },
    ],
  },
  {
    kind: "link",
    id: "archive",
    to: "/archive",
    labelKey: "nav.archive",
    icon: LibraryIcon,
  },
];

// PEERS_NAV — admin-only entry that's appended to MAIN_NAV when the
// current user is an admin AND has at least one paired peer. The
// dropdown is dynamic (built from `useAllPeerLibraries`), so it lives
// outside this static config and is rendered directly by MainNav.
export const PEERS_NAV: NavItem = {
  kind: "link",
  id: "peers",
  to: "/peers",
  labelKey: "nav.peers",
  icon: Users,
};
