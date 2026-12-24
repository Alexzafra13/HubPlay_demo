import { Cpu, MemoryStick, Users } from "lucide-react";
import type { SystemStats } from "@/api/types";
import { PercentTimeline } from "@/components/admin/dashboard/PercentTimeline";
import { ChartCard } from "@/components/admin/dashboard/ChartCard";
import { KpiTile } from "@/components/admin/dashboard/KpiTile";
import { useTranslation } from "react-i18next";
import { formatBytes } from "@/utils/formatBytes";
import { type MetricsSample } from "./useMetricsHistory";

export function HostChartsRow({ history }: { history: MetricsSample[] }) {
  const { t } = useTranslation();
  const empty = history.length < 2;
  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
      <ChartCard
        icon={Cpu}
        title={t("admin.systemCharts.cpuTitle", {
          defaultValue: "CPU últimos minutos",
        })}
        empty={empty}
        emptyText={t("admin.systemCharts.collecting", {
          defaultValue: "Recogiendo datos…",
        })}
        height={180}
      >
        <PercentTimeline
          label={t("admin.systemHost.cpu", { defaultValue: "CPU" })}
          samples={history.map((h) => ({ ts: h.ts, value: h.cpuPercent }))}
        />
      </ChartCard>
      <ChartCard
        icon={MemoryStick}
        title={t("admin.systemCharts.ramTitle", {
          defaultValue: "RAM últimos minutos",
        })}
        empty={empty}
        emptyText={t("admin.systemCharts.collecting", {
          defaultValue: "Recogiendo datos…",
        })}
        height={180}
      >
        <PercentTimeline
          label={t("admin.systemHost.ram", { defaultValue: "RAM" })}
          samples={history.map((h) => ({ ts: h.ts, value: h.ramPercent }))}
        />
      </ChartCard>
    </div>
  );
}

// Lo que ocupa HubPlay en sí: una línea basta, los discos ya van en su anillo.
export function StorageLine({ stats }: { stats: SystemStats }) {
  const { t } = useTranslation();
  const images = stats.storage.image_dir_bytes;
  const cache = stats.storage.transcode_cache_bytes;
  const database = stats.database.size_bytes;
  return (
    <p className="text-sm text-text-muted">
      {t("admin.system.ownStorage", {
        total: formatBytes(images + cache + database),
        images: formatBytes(images),
        cache: formatBytes(cache),
        database: formatBytes(database),
      })}
    </p>
  );
}

// ─── Runtime row (Go process internals) ────────────────────────────

export function RuntimeRow({
  stats,
  history,
}: {
  stats: SystemStats;
  history: MetricsSample[];
}) {
  const { t } = useTranslation();
  const r = stats.runtime;
  return (
    <section className="flex flex-col gap-3">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <KpiTile
          label={t("admin.systemRuntime.memAlloc", {
            defaultValue: "Heap usado",
          })}
          icon={MemoryStick}
          value={r.memory_alloc_mb.toFixed(1)}
          unit="MB"
          sparkline={history.map((h) => h.memMb)}
          hint={t("admin.systemRuntime.memAllocHint", {
            defaultValue: "Heap de Go activo, no la RAM del host.",
          })}
        />
        <KpiTile
          label={t("admin.systemRuntime.memSys", {
            defaultValue: "Reservado al SO",
          })}
          icon={MemoryStick}
          value={r.memory_sys_mb.toFixed(1)}
          unit="MB"
          hint={t("admin.systemRuntime.memSysHint", {
            defaultValue: "Memoria que el runtime ha pedido al sistema.",
          })}
        />
        <KpiTile
          label={t("admin.systemRuntime.goroutines", {
            defaultValue: "Goroutines",
          })}
          icon={Users}
          value={r.goroutines.toLocaleString()}
          hint={`${r.cpu_count} CPU · ${r.os}/${r.arch}`}
        />
      </div>
    </section>
  );
}
