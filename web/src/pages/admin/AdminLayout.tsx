import { useState } from "react";
import { Link, Outlet, useLocation } from "react-router";
import { useTranslation } from "react-i18next";
import { ChevronDown } from "lucide-react";

import { ADMIN_NAV, type AdminSection } from "./adminNav";

// Admin shell: a grouped sidebar on wide screens, a section switcher on
// phones. The old layout stacked six top tabs (clipped on mobile) and
// pushed everything "server" into one very long page; the grouped menu
// gives each concern its own short page. See adminNav.ts.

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
        "group relative flex items-center gap-2.5 rounded-[--radius-sm] px-2.5 py-1.5 text-[13.5px] transition-colors",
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
  return (
    <div className="flex flex-col gap-5">
      {ADMIN_NAV.map((group) => (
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

/** Phone: the current section as a button that opens the full menu. */
function MobileSwitcher() {
  const { t } = useTranslation();
  const active = useActiveSection();
  const [open, setOpen] = useState(false);
  const Icon = active?.icon;
  return (
    <div className="lg:hidden">
      <button
        type="button"
        aria-expanded={open}
        aria-controls="admin-mobile-nav"
        onClick={() => setOpen((o) => !o)}
        className="flex w-full items-center gap-2.5 rounded-[--radius-md] border border-border bg-bg-card px-3 py-2.5 text-left text-sm text-text-primary"
      >
        {Icon && <Icon className="size-4 shrink-0 text-accent" />}
        <span className="flex-1 truncate">
          {active
            ? t(active.labelKey, { defaultValue: active.label })
            : t("admin.title")}
        </span>
        <ChevronDown
          className={`size-4 text-text-muted transition-transform ${open ? "rotate-180" : ""}`}
          aria-hidden="true"
        />
      </button>
      {open && (
        <nav
          id="admin-mobile-nav"
          aria-label={t("admin.title")}
          className="mt-2 rounded-[--radius-md] border border-border bg-bg-card p-3 pl-5"
        >
          <NavGroups onNavigate={() => setOpen(false)} />
        </nav>
      )}
    </div>
  );
}

export default function AdminLayout() {
  const { t } = useTranslation();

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
          <MobileSwitcher />
        </aside>

        <div className="min-w-0">
          <Outlet />
        </div>
      </div>
    </div>
  );
}
