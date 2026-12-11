import {
  Home as HomeIcon,
  Film,
  Tv,
  Radio,
  Library as LibraryIcon,
  Users,
  type LucideIcon,
} from "lucide-react";

// Barra de navegación (MainNav en PC, MobileTabBar en móvil). Solo
// enlaces, como Netflix o Apple TV: géneros, colecciones y bibliotecas
// están en la propia página de Películas / Series, no en desplegables.

export type NavItem = {
  id: string;
  to: string;
  labelKey: string;
  icon: LucideIcon;
  /** Solo activo en la ruta exacta (la portada). */
  end?: boolean;
};

export const MAIN_NAV: NavItem[] = [
  { id: "home", to: "/", end: true, labelKey: "nav.home", icon: HomeIcon },
  { id: "movies", to: "/movies", labelKey: "nav.movies", icon: Film },
  { id: "series", to: "/series", labelKey: "nav.series", icon: Tv },
  { id: "live-tv", to: "/live-tv", labelKey: "nav.liveTV", icon: Radio },
  { id: "archive", to: "/archive", labelKey: "nav.archive", icon: LibraryIcon },
];

// Servidores amigos: solo admin y con alguno emparejado (MainNav y el
// menú del avatar deciden).
export const PEERS_NAV: NavItem = {
  id: "peers",
  to: "/peers",
  labelKey: "nav.peers",
  icon: Users,
};
