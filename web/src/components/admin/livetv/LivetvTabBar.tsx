import { useRef } from "react";
import { useTranslation } from "react-i18next";

export type TabKey = "sources" | "without-epg" | "unhealthy" | "schedule" | "channel-order";

interface TabBarProps {
  libraryId: string;
  active: TabKey;
  onSelect: (tab: TabKey) => void;
  sourcesCount: number;
  sourcesHaveErrors: boolean;
  withoutEPGCount: number;
  unhealthyCount: number;
  scheduleEnabledCount: number;
  scheduleHasErrors: boolean;
}

/**
 * TabBar — keyboard-accessible tab list following the WAI-ARIA
 * Authoring Practices pattern:
 *  - Only the active tab is in the tab stop (tabIndex=0); others are
 *    tabIndex=-1 so Tab jumps straight to the tabpanel.
 *  - ← / → cycle between visible tabs.
 *  - Home / End jump to first / last.
 *  - ids on each tab + aria-controls link to the tabpanel below so
 *    screen readers announce the relationship.
 */
export function TabBar({
  libraryId,
  active,
  onSelect,
  sourcesCount,
  sourcesHaveErrors,
  withoutEPGCount,
  unhealthyCount,
  scheduleEnabledCount,
  scheduleHasErrors,
}: TabBarProps) {
  const { t } = useTranslation();
  const tabsRef = useRef<Array<HTMLButtonElement | null>>([]);

  // Order = how often the admin needs each surface. "Actualizaciones"
  // (was "Programación") is the automatic refresh schedule — the old
  // name read as TV programming, which is what the EPG tab is about.
  const tabs: Array<{
    key: TabKey;
    label: string;
    count: number;
    tone: "default" | "warning";
    show: boolean;
  }> = [
    {
      key: "channel-order",
      label: t("admin.livetv.tabs.channelOrder", { defaultValue: "Canales" }),
      count: 0,
      tone: "default",
      show: true,
    },
    {
      key: "sources",
      label: t("admin.livetv.tabs.sources", { defaultValue: "Guía EPG" }),
      count: sourcesCount,
      tone: sourcesHaveErrors ? "warning" : "default",
      show: true,
    },
    {
      key: "without-epg",
      label: t("admin.livetv.tabs.withoutEPG", { defaultValue: "Sin guía" }),
      count: withoutEPGCount,
      tone: "default",
      show: withoutEPGCount > 0,
    },
    {
      key: "unhealthy",
      label: t("admin.livetv.tabs.unhealthy", { defaultValue: "Con fallos" }),
      count: unhealthyCount,
      tone: "warning",
      show: unhealthyCount > 0,
    },
    {
      key: "schedule",
      label: t("admin.livetv.tabs.schedule", { defaultValue: "Actualizaciones" }),
      count: scheduleEnabledCount,
      tone: scheduleHasErrors ? "warning" : "default",
      show: true,
    },
  ];
  const visible = tabs.filter((tb) => tb.show);

  function handleKeyDown(e: React.KeyboardEvent, currentIndex: number) {
    let nextIndex: number;
    if (e.key === "ArrowRight") nextIndex = (currentIndex + 1) % visible.length;
    else if (e.key === "ArrowLeft") nextIndex = (currentIndex - 1 + visible.length) % visible.length;
    else if (e.key === "Home") nextIndex = 0;
    else if (e.key === "End") nextIndex = visible.length - 1;
    else return;
    e.preventDefault();
    onSelect(visible[nextIndex].key);
    tabsRef.current[nextIndex]?.focus();
  }

  return (
    <div
      className="flex gap-1 overflow-x-auto border-b border-border px-2 [scrollbar-width:none] sm:px-3 [&::-webkit-scrollbar]:hidden"
      role="tablist"
      aria-label={t("admin.livetv.tabsLabel", {
        defaultValue: "Secciones de la biblioteca livetv",
      })}
    >
      {visible.map((tb, i) => {
        const isActive = tb.key === active;
        const baseStyle = isActive
          ? "border-accent text-text-primary"
          : "border-transparent text-text-muted hover:text-text-primary";
        return (
          <button
            key={tb.key}
            ref={(el) => {
              tabsRef.current[i] = el;
            }}
            type="button"
            role="tab"
            id={`livetv-tab-${libraryId}-${tb.key}`}
            aria-selected={isActive}
            aria-controls={`livetv-panel-${libraryId}-${tb.key}`}
            tabIndex={isActive ? 0 : -1}
            onClick={() => onSelect(tb.key)}
            onKeyDown={(e) => handleKeyDown(e, i)}
            className={`-mb-px inline-flex shrink-0 items-center whitespace-nowrap border-b-2 px-3 py-3 text-sm font-medium transition-colors ${baseStyle}`}
          >
            <span>{tb.label}</span>
            {tb.count > 0 ? (
              <span
                className={`ml-2 inline-flex items-center justify-center rounded-full px-1.5 py-0.5 text-[11px] tabular-nums ${
                  tb.tone === "warning"
                    ? "bg-warning/10 text-warning"
                    : "bg-accent/10 text-accent-light"
                }`}
              >
                {tb.count}
              </span>
            ) : null}
          </button>
        );
      })}
    </div>
  );
}
