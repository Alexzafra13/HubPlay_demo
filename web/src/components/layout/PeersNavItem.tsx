import { NavLink } from "react-router";
import { useTranslation } from "react-i18next";
import { m, AnimatePresence } from "framer-motion";
import { ChevronDown } from "lucide-react";
import type { FederationUnifiedLibrary } from "@/api/types";
import { PEERS_NAV } from "./navConfig";
import { GlassPanel } from "@/components/common/GlassPanel";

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
            initial={{ opacity: 0, y: -4 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -4 }}
            transition={{ duration: 0.14, ease: [0.32, 0.72, 0, 1] }}
            role="menu"
            aria-label={label}
            className="absolute left-1/2 top-full z-50 mt-3 -translate-x-1/2"
          >
            <GlassPanel className="w-[340px] shadow-2xl shadow-black/40">
              <div className="max-h-[60vh] space-y-3 overflow-y-auto p-4">
                {Array.from(grouped.entries()).map(
                  ([peerId, { name, libs }]) => (
                    <div key={peerId}>
                      <p
                        className="mb-1.5 truncate px-2.5 text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45"
                        title={name}
                      >
                        {name}
                      </p>
                      <ul className="flex flex-col gap-0.5">
                        {libs.map((lib) => (
                          <li key={lib.library_id}>
                            <NavLink
                              to={`/peers/${peerId}/libraries/${lib.library_id}`}
                              onClick={onCloseImmediate}
                              role="menuitem"
                              className="block truncate rounded-xl px-2.5 py-2 text-[13.5px] text-white/85 transition-colors hover:bg-white/10 hover:text-white"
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
                className="flex items-center justify-between border-t border-white/10 px-5 py-3 text-[12.5px] font-semibold text-accent transition-colors hover:text-accent-light"
              >
                <span>
                  {t("navMenu.peers.viewAll", { defaultValue: "Ver todos" })}
                </span>
                <span aria-hidden>→</span>
              </NavLink>
            </GlassPanel>
          </m.div>
        )}
      </AnimatePresence>
    </div>
  );
}
