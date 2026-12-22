import { Link, Navigate, Outlet, useLocation } from "react-router";
import { useTranslation } from "react-i18next";
import { ChevronLeft, ChevronRight } from "lucide-react";

import { useMe } from "@/api/hooks";
import { EmptyState } from "@/components/common";
import { GlassPanel } from "@/components/common/GlassPanel";
import { useIsMobile } from "@/hooks/useIsMobile";

import { ADMIN_NAV, canOpenSection, visibleAdminNav, type AdminSection } from "./adminNav";

// Admin shell: a grouped sidebar on wide screens. En móvil /admin es la
// lista de secciones y cada sección enlaza de vuelta a ella. See adminNav.ts.

/** Longest-prefix match so /admin/system/playback activates
 *  "Reproducción" and not "Estado" (/admin/system). */
function useActiveSection(): AdminSection | undefined {
  const { pathname } = useLocation();
  let best: AdminSection | undefined;
  for (const g of ADMIN_NAV) {
    for (const it of g.items) {
      if (
        (pathname === it.to || pathname.startsWith(it.to + "/")) &&
        (!best || it.to.length > best.to.length)
      ) {
        best = it;
      }
    }
  }
  return best;
}

function NavItem({ item, onNavigate }: { item: AdminSection; onNavigate?: () => void }) {
  const { t } = useTranslation();
  const active = useActiveSection();
  const isActive = active?.id === item.id;
  const Icon = item.icon;
  return (
    <Link
      to={item.to}
      onClick={onNavigate}
      aria-current={isActive ? "page" : undefined}
      className={[
        "group relative flex items-center gap-2.5 rounded-(--radius-sm) px-2.5 py-1.5 text-[13.5px] transition-colors",
        isActive
          ? "bg-bg-active text-text-primary"
          : "text-text-secondary hover:bg-bg-hover hover:text-text-primary",
      ].join(" ")}
    >
      {isActive && (
        <span
          aria-hidden="true"
          className="absolute inset-y-1.5 -left-3 w-0.5 rounded-full bg-accent"
        />
      )}
      <Icon
        className={[
          "size-4 shrink-0",
          isActive ? "text-accent" : "text-text-muted group-hover:text-text-secondary",
        ].join(" ")}
      />
      {t(item.labelKey, { defaultValue: item.label })}
    </Link>
  );
}

function NavGroups({ onNavigate }: { onNavigate?: () => void }) {
  const { t } = useTranslation();
  const nav = visibleAdminNav(useMe().data);
  return (
    <div className="flex flex-col gap-5">
      {nav.map((group) => (
        <div key={group.id}>
          <p className="mb-1 px-2.5 text-xs font-medium text-text-muted">
            {t(group.labelKey, { defaultValue: group.label })}
          </p>
          <ul className="flex flex-col gap-px">
            {group.items.map((item) => (
              <li key={item.id}>
                <NavItem item={item} onNavigate={onNavigate} />
              </li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  );
}

/** Móvil: la portada de administración es la lista de secciones, como los
 *  Ajustes del iPhone. En PC la barra lateral ya hace ese papel. */
export function AdminIndex() {
  const isPhone = useIsMobile(1024);
  return isPhone ? <AdminMenuList /> : <Navigate to="dashboard" replace />;
}

function AdminMenuList() {
  const { t } = useTranslation();
  const nav = visibleAdminNav(useMe().data);
  return (
    <nav aria-label={t("admin.title")} className="flex flex-col gap-6">
      <h1 className="px-1 text-3xl font-bold tracking-tight text-text-primary">
        {t("admin.title")}
      </h1>
      {nav.map((group) => (
        <section key={group.id}>
          <h2 className="mb-2 px-4 text-xs font-medium uppercase tracking-wide text-text-muted">
            {t(group.labelKey, { defaultValue: group.label })}
          </h2>
          <GlassPanel>
            <ul className="relative divide-y divide-white/10">
              {group.items.map((item) => {
                const Icon = item.icon;
                return (
                  <li key={item.id}>
                    <Link
                      to={item.to}
                      className="flex min-h-14 items-center gap-3.5 px-4 py-2.5 active:bg-white/10"
                    >
                      <span className="grid size-8 shrink-0 place-items-center rounded-[9px] bg-accent/20 text-accent">
                        <Icon className="size-[18px]" />
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block text-[15px] text-white">
                          {t(item.labelKey, { defaultValue: item.label })}
                        </span>
                        <span className="block truncate text-xs text-white/55">
                          {t(item.descriptionKey, { defaultValue: item.description })}
                        </span>
                      </span>
                      <ChevronRight className="size-4 shrink-0 text-white/35" aria-hidden="true" />
                    </Link>
                  </li>
                );
              })}
            </ul>
          </GlassPanel>
        </section>
      ))}
    </nav>
  );
}

/** Móvil, dentro de una sección: vuelta a la lista. Sirve también al
 *  entrar por enlace directo, donde la flecha de arriba lleva a inicio. */
function MobileBack() {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  if (pathname === "/admin" || pathname === "/admin/") return null;
  return (
    <Link
      to="/admin"
      className="-ml-1 inline-flex items-center gap-0.5 self-start py-1 text-sm text-accent lg:hidden"
    >
      <ChevronLeft className="size-4" aria-hidden="true" />
      {t("admin.title")}
    </Link>
  );
}

export default function AdminLayout() {
  const { t } = useTranslation();
  const active = useActiveSection();
  const { data: me } = useMe();

  return (
    <div className="mx-auto w-full max-w-[1400px] px-4 py-6 sm:px-8 sm:py-8">
      <div className="flex flex-col gap-5 lg:grid lg:grid-cols-[208px_minmax(0,1fr)] lg:gap-10">
        <aside className="lg:sticky lg:top-[calc(var(--topbar-height)+2rem)] lg:self-start">
          <p className="mb-4 hidden px-2.5 text-[15px] font-semibold text-text-primary lg:block">
            {t("admin.title")}
          </p>
          <nav aria-label={t("admin.title")} className="hidden pl-3 lg:block">
            <NavGroups />
          </nav>
          <MobileBack />
        </aside>

        <div className="min-w-0">
          {active && !canOpenSection(active, me) ? (
            <EmptyState
              title={t("admin.noPermission.title")}
              description={t("admin.noPermission.hint")}
            />
          ) : (
            <Outlet />
          )}
        </div>
      </div>
    </div>
  );
}
