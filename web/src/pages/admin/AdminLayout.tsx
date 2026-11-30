import { NavLink, Outlet } from "react-router";
import { useTranslation } from 'react-i18next';
import {
  LayoutDashboard,
  Library,
  Users,
  Network,
  Magnet,
  Settings2,
} from "lucide-react";

// Pestañas raíz del admin. La pestaña "Servidores" (federación) vivía
// como sección al final de "Usuarios", pero conceptualmente son
// cosas distintas: usuarios = personas con login en este servidor;
// servidores = peers HubPlay que comparten catálogo. Las separo
// para que cada panel tenga un único modelo mental.
const tabs = [
  { key: "admin.tabs.summary", to: "/admin/dashboard", icon: LayoutDashboard },
  { key: "admin.tabs.library", to: "/admin/libraries", icon: Library },
  { key: "admin.tabs.users", to: "/admin/users", icon: Users },
  { key: "admin.tabs.servers", to: "/admin/federation", icon: Network },
  { key: "admin.tabs.indexers", to: "/admin/indexers", icon: Magnet },
  { key: "admin.tabs.system", to: "/admin/system", icon: Settings2 },
] as const;

export default function AdminLayout() {
  const { t } = useTranslation();

  return (
    <div className="flex flex-col gap-6 px-4 py-6 sm:px-10 sm:py-8">
      <h1 className="text-2xl font-semibold text-text-primary sm:text-3xl">
        {t('admin.title')}
      </h1>

      {/* Tab Navigation. On narrow viewports the nav scrolls horizontally
          inside its own track (negative margin pulls it to the screen
          edge so the first tab isn't visually clipped) instead of
          forcing the whole page wider than the viewport. */}
      <nav className="-mx-4 flex gap-1 overflow-x-auto border-b border-border px-4 [scrollbar-width:none] sm:mx-0 sm:gap-2 sm:px-0 [&::-webkit-scrollbar]:hidden">
        {tabs.map((tab) => (
          <NavLink
            key={tab.to}
            to={tab.to}
            className={({ isActive }) =>
              [
                "-mb-px inline-flex shrink-0 items-center gap-2 whitespace-nowrap border-b-2 px-2.5 pb-3 pt-1 text-sm font-medium transition-colors",
                isActive
                  ? "border-accent text-text-primary"
                  : "border-transparent text-text-muted hover:text-text-primary",
              ].join(" ")
            }
          >
            <tab.icon
              className="size-4 shrink-0"
              aria-hidden="true"
            />
            {t(tab.key)}
          </NavLink>
        ))}
      </nav>

      {/* Nested route content */}
      <Outlet />
    </div>
  );
}
