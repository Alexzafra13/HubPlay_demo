import { NavLink, useLocation } from "react-router";
import { useTranslation } from "react-i18next";
import { GlassLens } from "@/components/liquid-glass/glass-lens";
import { HubGlass } from "@/components/liquid-glass/HubGlass";
import { MAIN_NAV, type NavItem } from "./navConfig";

// Barra de pestañas del móvil, estilo iOS: una pastilla de cristal
// flotando abajo y una lente que viaja a la pestaña elegida. Sustituye
// al menú hamburguesa; los submenús (géneros, orden) quedan en cada página.
export function MobileTabBar() {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const active = MAIN_NAV.find((item) => isActive(item, pathname))?.id ?? null;

  return (
    <nav
      aria-label={t("nav.main")}
      className="fixed inset-x-3 z-40 md:hidden"
      style={{ bottom: "calc(env(safe-area-inset-bottom) + 10px)" }}
    >
      <div data-glass-host="" className="relative rounded-full border border-white/15 bg-white/10 p-1 backdrop-blur-md">
        <HubGlass swell={false} tint={0.45} blur={2} />
        <div
          role="tablist"
          data-glass-host=""
          className="relative isolate flex items-stretch gap-0.5 rounded-full"
        >
          {/* La lente tiene que ser el primer hijo del contenedor. */}
          <GlassLens value={active} orientation="horizontal" />
          {MAIN_NAV.map((item) => {
            const selected = item.id === active;
            const Icon = item.icon;
            return (
              <NavLink
                key={item.id}
                to={item.to}
                end={item.kind === "link" && item.end}
                role="tab"
                aria-selected={selected}
                className={[
                  "relative flex h-[52px] min-w-0 flex-1 flex-col items-center justify-center gap-0.5 rounded-full text-[10px] font-semibold outline-none select-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-accent [[data-glass-moving]_&]:transition-none",
                  selected
                    ? "text-white [[data-glass-traveling]_&]:text-neutral-400"
                    : "text-neutral-400 hover:text-white",
                ].join(" ")}
              >
                {selected && (
                  <span
                    aria-hidden
                    data-glass-highlight=""
                    className="absolute inset-0 rounded-full bg-neutral-700 [[data-glass-moving]_&]:opacity-0"
                  />
                )}
                <Icon className="relative z-20 size-[22px]" strokeWidth={1.8} />
                <span className="relative z-20 max-w-full truncate px-1">{t(item.labelKey)}</span>
              </NavLink>
            );
          })}
        </div>
      </div>
    </nav>
  );
}

// "/" solo cuenta en la portada exacta; el resto por prefijo (igual que MainNav).
function isActive(item: NavItem, pathname: string) {
  if (item.kind === "link" && item.end) return pathname === item.to;
  const base = item.to.split("?")[0];
  return pathname === base || pathname.startsWith(base + "/");
}
