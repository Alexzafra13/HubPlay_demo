import { useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import {
  queryKeys,
  useChannelHealthSummary,
  useLibraryEPGSources,
  useScheduledJobs,
} from "@/api/hooks";
import { useEventStream } from "@/hooks/useEventStream";
import type { LibraryEPGSource } from "@/api/types";
import { ChannelsWithoutEPGPanel } from "./ChannelsWithoutEPGPanel";
import { EPGSourcesPanel } from "./EPGSourcesPanel";
import { ScheduledJobsPanel } from "./ScheduledJobsPanel";
import { UnhealthyChannelsPanel } from "./UnhealthyChannelsPanel";
import { AdminChannelOrderPanel } from "./AdminChannelOrderPanel";
import type { TFunction } from "i18next";
import { GlassPanel } from "@/components/common/GlassPanel";

type HealthStatus = "ok" | "warning" | "critical" | "pending";
type TabKey = "sources" | "without-epg" | "unhealthy" | "schedule" | "channel-order";

interface HealthReport {
  status: HealthStatus;
  label: string;
  detail: string;
}

/**
 * LivetvAdminPanel — single admin surface for every livetv library.
 * Replaces the old "three stacked panels" layout with:
 *
 *   1. Compact header: status dot + health label + stats strip.
 *   2. Tab switcher (sources / sin guía / con problemas). Tabs with a
 *      zero count are hidden entirely so the admin doesn't scan past
 *      irrelevant chrome.
 *   3. Body = whichever sub-panel matches the active tab.
 *
 * Auto-selects the problem tab on mount when the library is in a
 * warning state caused by unhealthy channels or orphan channels —
 * that's where the admin's attention is needed. Otherwise defaults to
 * "sources" because that's the primary configuration surface.
 */
export function LivetvAdminPanel({
  libraryId,
  totalChannels,
}: {
  libraryId: string;
  totalChannels: number;
}) {
  const { t } = useTranslation();
  // Always-on, cheap. The summary is the only thing the panel header
  // and the tab badges read from on first paint — it's three integers
  // per library, ~80 bytes on the wire.
  const { data: summary } = useChannelHealthSummary(libraryId);
  const unhealthyCount = summary?.unhealthy_count ?? 0;
  const withoutEPGCount = summary?.without_epg_count ?? 0;

  // sources + schedule are small (a handful of rows each at most),
  // so they stay eagerly loaded — the warning-dot decoration on the
  // sources tab needs sources.last_status, and the schedule badge
  // needs the enabled count, neither of which can come from a
  // count-only summary.
  const { data: sources = [] } = useLibraryEPGSources(libraryId);
  const { data: schedule = [] } = useScheduledJobs(libraryId);

  // The heavy unhealthy / without-epg lists used to be eagerly
  // fetched here just so the panel could render `.length` in the
  // header. They're now loaded by the corresponding sub-panels
  // themselves — only when their tab mounts — so this component
  // never carries hundreds of KB of channel rows it doesn't render.
  const [tabOverride, setTabOverride] = useState<TabKey | null>(null);
  // Landing tab: with no EPG source yet, setting one up is the first
  // job, so open "Guía EPG". Once the guide is wired the day-to-day
  // work is curating channels, so open "Canales". Problems have their
  // own coloured status banner above the tabs.
  const defaultTab: TabKey = sources.length === 0 ? "sources" : "channel-order";
  const tab = tabOverride ?? defaultTab;

  // Real-time push: when the backend's prober/proxy/playback-failure
  // path flips a channel between health buckets it publishes
  // `channel.health.changed`. We invalidate the unhealthy-list and
  // channel-list caches so the admin sees the change without polling
  // and without a manual refresh. Filter on library_id so a flap on
  // another library doesn't churn this panel's queries.
  const queryClient = useQueryClient();
  // Coalesce a burst of events (e.g. a probe pass that flips many
  // channels back-to-back) into a single invalidation pair. Without
  // this, an N-channel burst yields N refetches even when the result
  // is identical — wasted bytes for the admin and the server.
  const invalidateTimerRef = useRef<number | null>(null);
  useEventStream("channel.health.changed", (raw) => {
    try {
      const evt = JSON.parse(raw) as { library_id?: string };
      if (evt.library_id && evt.library_id !== libraryId) return;
    } catch {
      // Malformed payload — fall through to invalidate. Cheap and
      // self-correcting; better than swallowing a real change.
    }
    if (invalidateTimerRef.current !== null) return;
    invalidateTimerRef.current = window.setTimeout(() => {
      invalidateTimerRef.current = null;
      queryClient.invalidateQueries({
        queryKey: queryKeys.unhealthyChannels(libraryId),
      });
      queryClient.invalidateQueries({
        queryKey: queryKeys.channels(libraryId),
      });
      // The summary is what the badge dot + stats strip read from
      // when the unhealthy tab isn't open, so it must invalidate
      // alongside the heavy list — otherwise the operator's view
      // disagrees with itself depending on which tab is active.
      queryClient.invalidateQueries({
        queryKey: queryKeys.channelHealthSummary(libraryId),
      });
    }, 250);
  });

  const health = useMemo<HealthReport>(
    () =>
      computeHealth(t, totalChannels, sources, unhealthyCount, withoutEPGCount),
    [t, totalChannels, sources, unhealthyCount, withoutEPGCount],
  );

  const epgCoveragePct =
    totalChannels > 0
      ? Math.round(((totalChannels - withoutEPGCount) / totalChannels) * 100)
      : 0;
  const matched = Math.max(0, totalChannels - withoutEPGCount);

  return (
    <div className="flex flex-col gap-4">
      <StatusBanner health={health} />

      <StatsGrid
        total={totalChannels}
        matched={matched}
        coveragePct={epgCoveragePct}
        unhealthy={unhealthyCount}
        withoutEPG={withoutEPGCount}
      />

      <GlassPanel className="min-w-0">
      <TabBar
        libraryId={libraryId}
        active={tab}
        onSelect={setTabOverride}
        sourcesCount={sources.length}
        sourcesHaveErrors={sources.some((s) => s.last_status === "error")}
        withoutEPGCount={withoutEPGCount}
        unhealthyCount={unhealthyCount}
        scheduleEnabledCount={schedule.filter((j) => j.enabled).length}
        scheduleHasErrors={schedule.some((j) => j.last_status === "error")}
        // Always shown: the GET /schedule endpoint synthesises two
        // placeholder rows for libraries without schedules so the tab
        // has stable content from first paint. Gating on schedule.length
        // here would make the tab appear after the initial fetch, which
        // flickers the tab bar on load.
        showSchedule={true}
      />

      <div
        id={`livetv-panel-${libraryId}-${tab}`}
        role="tabpanel"
        aria-labelledby={`livetv-tab-${libraryId}-${tab}`}
        className="min-w-0 p-3 sm:p-5"
      >
        {tab === "sources" ? (
          <EPGSourcesPanel libraryId={libraryId} />
        ) : null}
        {tab === "without-epg" && withoutEPGCount > 0 ? (
          <ChannelsWithoutEPGPanel libraryId={libraryId} />
        ) : null}
        {tab === "unhealthy" && unhealthyCount > 0 ? (
          <UnhealthyChannelsPanel libraryId={libraryId} />
        ) : null}
        {tab === "schedule" ? (
          <ScheduledJobsPanel libraryId={libraryId} />
        ) : null}
        {tab === "channel-order" ? (
          <AdminChannelOrderPanel libraryId={libraryId} />
        ) : null}
      </div>
      </GlassPanel>
    </div>
  );
}

// ─── Sub-components ──────────────────────────────────────────────────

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
  showSchedule: boolean;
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
function TabBar({
  libraryId,
  active,
  onSelect,
  sourcesCount,
  sourcesHaveErrors,
  withoutEPGCount,
  unhealthyCount,
  scheduleEnabledCount,
  scheduleHasErrors,
  showSchedule,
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
      show: showSchedule,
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

function StatusDot({ status }: { status: HealthStatus }) {
  const config = {
    ok: { color: "bg-success", ring: "ring-success/30" },
    warning: { color: "bg-warning", ring: "ring-warning/30" },
    critical: { color: "bg-error", ring: "ring-error/30" },
    pending: { color: "bg-text-muted", ring: "ring-text-muted/30" },
  }[status];

  return (
    <span
      className={`mt-1.5 flex size-2.5 shrink-0 rounded-full ring-4 ${config.color} ${config.ring}`}
      aria-hidden="true"
    />
  );
}

/** One-line verdict on the library, tinted by severity. */
function StatusBanner({ health }: { health: HealthReport }) {
  const tone = {
    ok: "border-success/25 bg-success/5",
    warning: "border-warning/30 bg-warning/5",
    critical: "border-error/30 bg-error/5",
    pending: "border-border bg-bg-card",
  }[health.status];
  return (
    <div
      role="status"
      className={`flex items-start gap-3 rounded-(--radius-lg) border px-4 py-3 ${tone}`}
    >
      <StatusDot status={health.status} />
      <div className="min-w-0">
        <p className="text-sm font-semibold text-text-primary">{health.label}</p>
        {health.detail ? (
          <p className="mt-0.5 text-xs text-text-secondary">{health.detail}</p>
        ) : null}
      </div>
    </div>
  );
}

function StatsGrid({
  total,
  matched,
  coveragePct,
  unhealthy,
  withoutEPG,
}: {
  total: number;
  matched: number;
  coveragePct: number;
  unhealthy: number;
  withoutEPG: number;
}) {
  const { t } = useTranslation();
  return (
    <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4 sm:gap-3">
      <StatTile
        label={t("admin.livetv.stats.channelsTitle", { defaultValue: "Canales" })}
        value={total}
      />
      <StatTile
        label={t("admin.livetv.stats.epgTitle", { defaultValue: "Con guía" })}
        value={matched}
        suffix={total > 0 ? `(${coveragePct}%)` : undefined}
        bar={total > 0 ? coveragePct : undefined}
      />
      <StatTile
        label={t("admin.livetv.stats.withoutEPGTitle", { defaultValue: "Sin guía" })}
        value={withoutEPG}
        muted={withoutEPG === 0}
      />
      <StatTile
        label={t("admin.livetv.stats.unhealthyTitle", { defaultValue: "Con fallos" })}
        value={unhealthy}
        tone={unhealthy > 0 ? "warning" : undefined}
        muted={unhealthy === 0}
      />
    </dl>
  );
}

function StatTile({
  label,
  value,
  suffix,
  bar,
  tone,
  muted,
}: {
  label: string;
  value: number;
  suffix?: string;
  bar?: number;
  tone?: "warning";
  muted?: boolean;
}) {
  const valueColor =
    tone === "warning" ? "text-warning" : muted ? "text-text-muted" : "text-text-primary";
  return (
    <div className="min-w-0 rounded-(--radius-md) border border-border bg-bg-card px-3 py-2.5">
      <dt className="truncate text-[11px] font-medium uppercase tracking-wide text-text-muted">
        {label}
      </dt>
      <dd className="mt-1 flex items-baseline gap-1.5 tabular-nums">
        <span className={`text-xl font-semibold ${valueColor}`}>{value}</span>
        {suffix ? <span className="text-xs text-text-muted">{suffix}</span> : null}
      </dd>
      {bar !== undefined ? (
        <span
          className="mt-2 block h-1 w-full overflow-hidden rounded-full bg-border"
          aria-hidden="true"
        >
          <span
            className="block h-full rounded-full bg-accent"
            style={{ width: `${bar}%` }}
          />
        </span>
      ) : null}
    </div>
  );
}

// ─── Health computation ──────────────────────────────────────────────
//
// Translates raw counts into a single status + human label so the
// header conveys "is this library in trouble?" at a glance.

// Coverage threshold below which the library is considered to have an
// "EPG gap" worth surfacing as a warning. 70% is generous: most catalog
// sources cover ~80%+ of a country playlist, so dropping under this
// usually means the source died, the wrong source is selected, or the
// playlist drifted (channel renamed upstream).
const epgCoverageWarnPct = 70;

function computeHealth(
  t: TFunction,
  totalChannels: number,
  sources: LibraryEPGSource[],
  unhealthyCount: number,
  withoutEPGCount: number,
): HealthReport {
  if (totalChannels === 0) {
    return {
      status: "pending",
      label: t("admin.livetv.health.pending", {
        defaultValue: "Pendiente de importar",
      }),
      detail: t("admin.livetv.health.pendingHint", {
        defaultValue: 'Pulsa "Actualizar canales" para traer el M3U.',
      }),
    };
  }

  if (sources.length === 0) {
    return {
      status: "warning",
      label: t("admin.livetv.health.noSources", {
        defaultValue: "Sin fuente EPG",
      }),
      detail: t("admin.livetv.health.noSourcesHint", {
        defaultValue:
          "Los canales funcionan; la guía no aparecerá hasta añadir una fuente.",
      }),
    };
  }

  const failing = sources.filter((s) => s.last_status === "error").length;
  const neverRefreshed = sources.filter(
    (s) => s.last_status === "" || s.last_status === null,
  ).length;

  if (failing > 0 && failing === sources.length) {
    return {
      status: "critical",
      label: t("admin.livetv.health.allFailing", {
        defaultValue: "Todas las fuentes EPG fallan",
      }),
      detail: t("admin.livetv.health.allFailingHint", {
        defaultValue: "Revisa las URLs o añade una fuente alternativa.",
      }),
    };
  }

  const warnings: string[] = [];
  if (failing > 0) {
    warnings.push(
      t("admin.livetv.health.someFailing", {
        defaultValue: "{{count}} fuente(s) fallando",
        count: failing,
      }),
    );
  }
  if (unhealthyCount > 0) {
    warnings.push(
      t("admin.livetv.health.unhealthy", {
        defaultValue: "{{count}} canal(es) con fallos de conexión",
        count: unhealthyCount,
      }),
    );
  }
  // Low EPG coverage is a real problem: a "Live TV" tab that can't tell
  // you what's on now is half-broken. We only flag once the user has a
  // baseline (at least one source reported back), so a freshly-added
  // source doesn't immediately scream "warning".
  const epgPct =
    totalChannels > 0
      ? ((totalChannels - withoutEPGCount) / totalChannels) * 100
      : 100;
  const sourcesEverRefreshed = sources.some((s) => s.last_status === "ok");
  if (sourcesEverRefreshed && epgPct < epgCoverageWarnPct) {
    warnings.push(
      t("admin.livetv.health.lowEpgCoverage", {
        defaultValue: "cobertura EPG baja ({{pct}}%)",
        pct: Math.round(epgPct),
      }),
    );
  }
  if (warnings.length > 0) {
    return {
      status: "warning",
      label: t("admin.livetv.health.attention", {
        defaultValue: "Atención",
      }),
      detail: warnings.join(" · "),
    };
  }

  if (neverRefreshed === sources.length) {
    return {
      status: "pending",
      label: t("admin.livetv.health.neverRefreshed", {
        defaultValue: "EPG sin refrescar aún",
      }),
      detail: t("admin.livetv.health.neverRefreshedHint", {
        defaultValue: 'Pulsa "Actualizar EPG" para cargar la guía.',
      }),
    };
  }

  return {
    status: "ok",
    label: t("admin.livetv.health.ok", { defaultValue: "Todo en orden" }),
    detail: "",
  };
}
