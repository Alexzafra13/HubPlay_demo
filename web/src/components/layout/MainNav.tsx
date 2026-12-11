import { HubGlass } from "@/components/liquid-glass/HubGlass";
import { NavLink, useLocation } from "react-router";
import { useTranslation } from "react-i18next";
import { useAuthStore } from "@/store/auth";
import { useAllPeerLibraries } from "@/api/hooks/federation";
import { MAIN_NAV, PEERS_NAV, type NavItem } from "./navConfig";

// MainNav — barra central en PC. Solo enlaces: lo que antes iba en
// desplegables (géneros, colecciones, bibliotecas) está en cada página.
export function MainNav() {
  const isAdmin = useAuthStore((s) => s.user?.role === "admin");
  // Servidores amigos: solo admin y con alguno emparejado.
  const { data: peerLibs } = useAllPeerLibraries();
  const items =
    isAdmin && (peerLibs?.length ?? 0) > 0
      ? [...MAIN_NAV, PEERS_NAV]
      : MAIN_NAV;

  return (
    <nav
      aria-label="Main"
      data-glass-host=""
      className="hidden md:flex items-center gap-1 relative rounded-full px-1.5 py-1 border border-white/10 bg-white/5 backdrop-blur-md"
    >
      {/* Cristal líquido: tiene que ser el primer hijo del host. */}
      <HubGlass swell={false} tint={0.45} blur={1.5} />
      {items.map((item) => (
        <MainNavLink key={item.id} item={item} />
      ))}
    </nav>
  );
}

function MainNavLink({ item }: { item: NavItem }) {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  // Activo también en las fichas (/movies/:id) y subrutas.
  const active = item.end
    ? pathname === item.to
    : pathname === item.to || pathname.startsWith(item.to + "/");
  return (
    <NavLink
      to={item.to}
      end={item.end}
      className={[
        "relative flex items-center h-9 px-3 rounded-lg text-[13.5px] font-medium transition-colors",
        active
          ? "text-text-primary bg-bg-hover/60"
          : "text-text-secondary hover:text-text-primary hover:bg-bg-hover/40",
      ].join(" ")}
    >
      {t(item.labelKey)}
    </NavLink>
  );
}
