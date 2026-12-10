import { HubGlass } from "@/components/liquid-glass/HubGlass";
import { useCallback, useEffect, useRef, useState } from "react";
import { NavLink, useLocation } from "react-router";
import { useTranslation } from "react-i18next";
import { m, AnimatePresence } from "framer-motion";
import { ChevronDown } from "lucide-react";
import { useAuthStore } from "@/store/auth";
import { useAllPeerLibraries } from "@/api/hooks/federation";
import { MAIN_NAV, PEERS_NAV, type NavItem, type NavGroup } from "./navConfig";
import { SectionExtra } from "./MainNavExtras";
import { PeersNavItem } from "./PeersNavItem";

// MainNav — desktop center bar. Renders MAIN_NAV in order; each
// `menu` item opens a dropdown panel below the trigger on hover or
// click (same behavior on keyboard with Enter/Space). Hover-intent
// keeps the panel from flickering: we delay open by 80 ms so a
// quick mouseover on the way to the search bar doesn't pop a panel,
// and delay close by 200 ms so the cursor can travel from trigger to
// panel without the panel disappearing mid-trip.
//
// Switching active panels (cursor moves from one trigger to another
// while a panel is open) happens immediately — once the user has
// committed to "I'm browsing the menu", treat further trigger hovers
// as fast switches, not new openings.

const HOVER_OPEN_DELAY_MS = 80;
const HOVER_CLOSE_DELAY_MS = 200;

export function MainNav() {
  const { user } = useAuthStore();
  const isAdmin = user?.role === "admin";
  const location = useLocation();

  // Peers dropdown is dynamic and admin-only. Hook always runs (rules
  // of hooks); we just gate the UI.
  const { data: peerLibs } = useAllPeerLibraries();
  const peerCount = peerLibs?.length ?? 0;
  const showPeers = isAdmin && peerCount > 0;

  // ── Open-panel coordination ───────────────────────────────────────
  // Single `openId` so two panels never overlap. Two timers: one for
  // delayed open, one for delayed close. Switching between triggers
  // while open bypasses the open delay (immediate switch).
  const [openId, setOpenId] = useState<string | null>(null);
  const openTimerRef = useRef<number | null>(null);
  const closeTimerRef = useRef<number | null>(null);

  const clearTimers = useCallback(() => {
    if (openTimerRef.current !== null) {
      window.clearTimeout(openTimerRef.current);
      openTimerRef.current = null;
    }
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
  }, []);

  const scheduleOpen = useCallback(
    (id: string) => {
      // If something is already open, switch immediately — the user is
      // already in "menu browsing" mode.
      if (openId !== null && openId !== id) {
        clearTimers();
        setOpenId(id);
        return;
      }
      if (openId === id) {
        clearTimers();
        return;
      }
      clearTimers();
      openTimerRef.current = window.setTimeout(() => {
        setOpenId(id);
      }, HOVER_OPEN_DELAY_MS);
    },
    [openId, clearTimers],
  );

  const scheduleClose = useCallback(() => {
    clearTimers();
    closeTimerRef.current = window.setTimeout(() => {
      setOpenId(null);
    }, HOVER_CLOSE_DELAY_MS);
  }, [clearTimers]);

  const closeNow = useCallback(() => {
    clearTimers();
    setOpenId(null);
  }, [clearTimers]);

  // Close when route changes (the user clicked a link inside the panel).
  // Render-time guarded setState — pattern recommended by React 19 docs
  // for "adjust state when a prop changes". Calling clearTimers() here
  // touches refs in render; that's intentional — without cancelling
  // the pending hover-open timer, it would fire after navigation and
  // re-open the menu the user just left. The ref access is functionally
  // safe (writes nullable scalar fields, no concurrent reader during
  // render) so we suppress the rule narrowly with justification.
  const routeKey = location.pathname + location.search;
  const [lastRouteKey, setLastRouteKey] = useState(routeKey);
  if (lastRouteKey !== routeKey) {
    setLastRouteKey(routeKey);
    if (openId !== null) {
      // eslint-disable-next-line react-hooks/refs
      clearTimers();
      setOpenId(null);
    }
  }

  // Escape closes from anywhere. Patrón "latest value via ref" sobre
  // `closeNow` para no re-suscribir el listener cada vez que su
  // identidad cambia (depende de clearTimers que depende de refs).
  const closeNowRef = useRef(closeNow);
  useEffect(() => {
    closeNowRef.current = closeNow;
  }, [closeNow]);
  useEffect(() => {
    if (openId === null) return;
    function onKey(e: KeyboardEvent) {
      if (e.key === "Escape") {
        e.preventDefault();
        closeNowRef.current();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [openId]);

  useEffect(() => () => clearTimers(), [clearTimers]);

  // ── Active path detection ─────────────────────────────────────────
  // Items match by path prefix. "/" matches only the exact home route
  // so it doesn't claim every URL.
  const isItemActive = (item: NavItem) => {
    if (item.kind === "link" && item.end) {
      return location.pathname === item.to;
    }
    const base = item.to.split("?")[0];
    return (
      location.pathname === base || location.pathname.startsWith(base + "/")
    );
  };

  // ── Render ────────────────────────────────────────────────────────
  return (
    <nav
      aria-label="Main"
      data-glass-host=""
      className="hidden md:flex items-center gap-1 relative rounded-full px-1.5 py-1 border border-white/10 bg-white/5 backdrop-blur-md"
      onMouseLeave={scheduleClose}
    >
      {/* Cristal líquido: tiene que ser el primer hijo del host. */}
      <HubGlass swell={false} tint={0.45} blur={1.5} />
      {MAIN_NAV.map((item) => (
        <MainNavItem
          key={item.id}
          item={item}
          active={isItemActive(item)}
          isOpen={openId === item.id}
          onTriggerEnter={() => scheduleOpen(item.id)}
          onTriggerLeave={scheduleClose}
          onCloseImmediate={closeNow}
          onTriggerClick={() => {
            if (item.kind !== "menu") return;
            setOpenId((cur) => (cur === item.id ? null : item.id));
          }}
        />
      ))}

      {showPeers && (
        <PeersNavItem
          active={isItemActive(PEERS_NAV)}
          isOpen={openId === PEERS_NAV.id}
          peerLibs={peerLibs ?? []}
          onTriggerEnter={() => scheduleOpen(PEERS_NAV.id)}
          onTriggerLeave={scheduleClose}
          onCloseImmediate={closeNow}
          onTriggerClick={() => {
            setOpenId((cur) => (cur === PEERS_NAV.id ? null : PEERS_NAV.id));
          }}
        />
      )}
    </nav>
  );
}

// ─── Single nav item (link or menu trigger + panel) ─────────────────

interface MainNavItemProps {
  item: NavItem;
  active: boolean;
  isOpen: boolean;
  onTriggerEnter: () => void;
  onTriggerLeave: () => void;
  onTriggerClick: () => void;
  onCloseImmediate: () => void;
}

function MainNavItem({
  item,
  active,
  isOpen,
  onTriggerEnter,
  onTriggerLeave,
  onTriggerClick,
  onCloseImmediate,
}: MainNavItemProps) {
  const { t } = useTranslation();
  const label = t(item.labelKey);

  if (item.kind === "link") {
    return (
      <NavLink
        to={item.to}
        end={item.end}
        className={({ isActive }) =>
          [
            "relative flex items-center h-9 px-3 rounded-lg text-[13.5px] font-medium transition-colors",
            isActive || active
              ? "text-text-primary bg-bg-hover/60"
              : "text-text-secondary hover:text-text-primary hover:bg-bg-hover/40",
          ].join(" ")
        }
      >
        {label}
      </NavLink>
    );
  }

  return (
    <div
      className="relative"
      onMouseEnter={onTriggerEnter}
      onMouseLeave={onTriggerLeave}
    >
      <button
        type="button"
        onClick={onTriggerClick}
        aria-haspopup="menu"
        aria-expanded={isOpen}
        className={[
          "relative flex items-center gap-1.5 h-9 px-3 rounded-lg text-[13.5px] font-medium transition-colors",
          active || isOpen
            ? "text-text-primary bg-bg-hover/60"
            : "text-text-secondary hover:text-text-primary hover:bg-bg-hover/40",
        ].join(" ")}
      >
        <span className="relative inline-flex items-center gap-1.5">
          {label}
        </span>
        <ChevronDown
          className={[
            "size-3.5 transition-transform duration-200",
            isOpen ? "rotate-180" : "rotate-0",
          ].join(" ")}
          strokeWidth={1.7}
        />
      </button>

      <AnimatePresence>
        {isOpen && (
          <DropdownPanel
            sectionId={item.id}
            groups={item.groups}
            triggerLabel={label}
            onItemClick={onCloseImmediate}
          />
        )}
      </AnimatePresence>
    </div>
  );
}

// ─── Dropdown panel (shared between Movies / Series / TV en vivo) ───

function DropdownPanel({
  sectionId,
  groups,
  triggerLabel,
  onItemClick,
}: {
  sectionId: string;
  groups: NavGroup[];
  triggerLabel: string;
  onItemClick: () => void;
}) {
  const { t } = useTranslation();

  // Sections that get a third dynamic column (libraries, collections,
  // peers, favorite channels). The component renders its own empty
  // state, so we always reserve the column slot for these sections.
  const hasExtra =
    sectionId === "movies" || sectionId === "series" || sectionId === "live-tv";
  const totalCols = groups.length + (hasExtra ? 1 : 0);

  return (
    <m.div
      initial={{ opacity: 0, y: -6, scale: 0.985 }}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      exit={{ opacity: 0, y: -6, scale: 0.985 }}
      transition={{ duration: 0.14, ease: [0.32, 0.72, 0, 1] }}
      role="menu"
      aria-label={triggerLabel}
      className="absolute left-1/2 -translate-x-1/2 top-full mt-2 z-50 origin-top"
    >
      {/* Connector arrow — small visual anchor between trigger and panel. */}
      <span
        aria-hidden
        className="absolute left-1/2 -top-1.5 size-3 -translate-x-1/2 rotate-45 rounded-sm bg-bg-overlay border-l border-t border-border"
      />
      <div
        className="relative rounded-2xl border border-border bg-bg-overlay/95 backdrop-blur-2xl shadow-2xl shadow-black/50 overflow-hidden"
        style={{ minWidth: totalCols >= 3 ? 720 : 460 }}
      >
        <div
          className="grid gap-x-8 gap-y-2 p-5"
          style={{
            gridTemplateColumns: `repeat(${Math.min(totalCols, 3)}, minmax(0, 1fr))`,
          }}
        >
          {groups.map((g) => (
            <div key={g.labelKey} className="min-w-[180px]">
              <p className="px-2 mb-2 text-[10px] font-semibold uppercase tracking-[0.14em] text-text-muted">
                {t(g.labelKey)}
              </p>
              <ul className="flex flex-col">
                {g.links.map((link) => (
                  <li key={link.to}>
                    <NavLink
                      to={link.to}
                      onClick={onItemClick}
                      role="menuitem"
                      className="block px-2 py-1.5 rounded-md text-[13px] text-text-secondary hover:text-text-primary hover:bg-bg-hover transition-colors"
                    >
                      {t(link.labelKey)}
                    </NavLink>
                  </li>
                ))}
              </ul>
            </div>
          ))}
          {hasExtra && (
            <SectionExtra sectionId={sectionId} onItemClick={onItemClick} />
          )}
        </div>
      </div>
    </m.div>
  );
}
