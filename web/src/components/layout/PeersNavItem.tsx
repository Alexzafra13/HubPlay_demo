import { NavLink } from "react-router";
import { useTranslation } from "react-i18next";
import { m, AnimatePresence } from "framer-motion";
import { ChevronDown } from "lucide-react";
import type { FederationUnifiedLibrary } from "@/api/types";
import { PEERS_NAV } from "./navConfig";

export function PeersNavItem({
  active,
  isOpen,
  peerLibs,
  onTriggerEnter,
  onTriggerLeave,
  onTriggerClick,
  onCloseImmediate,
}: {
  active: boolean;
  isOpen: boolean;
  peerLibs: FederationUnifiedLibrary[];
  onTriggerEnter: () => void;
  onTriggerLeave: () => void;
  onTriggerClick: () => void;
  onCloseImmediate: () => void;
}) {
  const { t } = useTranslation();
  const label = t(PEERS_NAV.labelKey);

  // Group libraries by peer; preserves first-seen order.
  const grouped = new Map<
    string,
    { name: string; libs: FederationUnifiedLibrary[] }
  >();
  for (const row of peerLibs) {
    const entry = grouped.get(row.peer_id);
    if (entry) entry.libs.push(row);
    else grouped.set(row.peer_id, { name: row.peer_name, libs: [row] });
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
        {label}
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
          <m.div
            initial={{ opacity: 0, y: -6, scale: 0.985 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -6, scale: 0.985 }}
            transition={{ duration: 0.14, ease: [0.32, 0.72, 0, 1] }}
            role="menu"
            aria-label={label}
            className="absolute left-1/2 -translate-x-1/2 top-full mt-2 z-50 origin-top"
          >
            <span
              aria-hidden
              className="absolute left-1/2 -top-1.5 size-3 -translate-x-1/2 rotate-45 rounded-sm bg-bg-overlay border-l border-t border-border"
            />
            <div
              className="relative rounded-2xl border border-border bg-bg-overlay/95 backdrop-blur-2xl shadow-2xl shadow-black/50 overflow-hidden"
              style={{ minWidth: 320, maxWidth: 380 }}
            >
              <div className="p-4 space-y-3 max-h-[60vh] overflow-y-auto">
                {Array.from(grouped.entries()).map(
                  ([peerId, { name, libs }]) => (
                    <div key={peerId}>
                      <p
                        className="px-2 mb-1.5 text-[10px] font-semibold uppercase tracking-[0.14em] text-text-muted truncate"
                        title={name}
                      >
                        {name}
                      </p>
                      <ul className="flex flex-col">
                        {libs.map((lib) => (
                          <li key={lib.library_id}>
                            <NavLink
                              to={`/peers/${peerId}/libraries/${lib.library_id}`}
                              onClick={onCloseImmediate}
                              role="menuitem"
                              className="block px-2 py-1.5 rounded-md text-[13px] text-text-secondary hover:text-text-primary hover:bg-bg-hover transition-colors truncate"
                            >
                              {lib.library_name}
                            </NavLink>
                          </li>
                        ))}
                      </ul>
                    </div>
                  ),
                )}
              </div>
              <NavLink
                to={PEERS_NAV.to}
                onClick={onCloseImmediate}
                role="menuitem"
                className="flex items-center justify-between px-5 py-3 text-[12.5px] font-semibold text-accent border-t border-border-subtle hover:bg-bg-hover transition-colors"
              >
                <span>
                  {t("navMenu.peers.viewAll", { defaultValue: "Ver todos" })}
                </span>
                <span aria-hidden>→</span>
              </NavLink>
            </div>
          </m.div>
        )}
      </AnimatePresence>
    </div>
  );
}
