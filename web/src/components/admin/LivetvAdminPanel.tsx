import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import {
  queryKeys,
  useChannelHealthSummary,
  useLibraryEPGSources,
  useScheduledJobs,
} from "@/api/hooks";
import { useEventStream } from "@/hooks/useEventStream";
import type { Library } from "@/api/types";
import { ChannelsWithoutEPGPanel } from "./ChannelsWithoutEPGPanel";
import { EPGSourcesPanel } from "./EPGSourcesPanel";
import { ScheduledJobsPanel } from "./ScheduledJobsPanel";
import { UnhealthyChannelsPanel } from "./UnhealthyChannelsPanel";
import { AdminChannelOrderPanel } from "./AdminChannelOrderPanel";
import { computeHealth, hasBuiltInGuide } from "./livetv/health";
import { StatsGrid, StatusBanner } from "./livetv/LivetvStatus";
import { TabBar, type TabKey } from "./livetv/LivetvTabBar";
import { GlassPanel } from "@/components/common/GlassPanel";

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
  library,
}: {
  library: Library;
}) {
  const { t } = useTranslation();
  const libraryId = library.id;
  const totalChannels = library.item_count ?? 0;
  const builtInGuide = hasBuiltInGuide(library);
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
  const defaultTab: TabKey = sources.length === 0 && !builtInGuide ? "sources" : "channel-order";
  // Arreglado el último canal, su pestaña desaparece: se vuelve a la inicial
  // en vez de dejar el cuerpo vacío.
  const gone =
    (tabOverride === "without-epg" && withoutEPGCount === 0) ||
    (tabOverride === "unhealthy" && unhealthyCount === 0);
  const tab = tabOverride && !gone ? tabOverride : defaultTab;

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
      const evt = JSON.parse(raw) as { data?: { library_id?: string } };
      if (evt.data?.library_id && evt.data.library_id !== libraryId) return;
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

  const health = computeHealth(t, {
    totalChannels,
    sources,
    builtInGuide,
    unhealthyCount,
    withoutEPGCount,
  });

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
        {tab === "without-epg" ? (
          <ChannelsWithoutEPGPanel libraryId={libraryId} />
        ) : null}
        {tab === "unhealthy" ? (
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
