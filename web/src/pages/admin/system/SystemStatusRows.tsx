import { Cpu, HardDrive, MemoryStick, Users } from "lucide-react";
import type { SystemStats } from "@/api/types";
import { AreaTimeline } from "@/components/admin/dashboard/AreaTimeline";
import { ChartCard } from "@/components/admin/dashboard/ChartCard";
import { KpiTile } from "@/components/admin/dashboard/KpiTile";
import { useTranslation } from "react-i18next";
import { formatBytes } from "@/utils/formatBytes";
import { type MetricsSample } from "./useMetricsHistory";
import { GlassPanel } from "@/components/common/GlassPanel";

export function HostChartsRow({ history }: { history: MetricsSample[] }) {
  const { t } = useTranslation();
  const empty = history.length < 2;
  // Recharts necesita data plana - mapeamos a {label, value}.
  const cpuData = history.map((h) => ({
    label: new Date(h.ts).toLocaleTimeString(undefined, {
      hour: "2-digit",
      minute: "2-digit",
    }),
    value: h.cpuPercent,
  }));
  const ramData = history.map((h) => ({
    label: new Date(h.ts).toLocaleTimeString(undefined, {
      hour: "2-digit",
      minute: "2-digit",
    }),
    value: h.ramPercent,
  }));
  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
      <ChartCard
        icon={Cpu}
        title={t("admin.systemCharts.cpuTitle", {
          defaultValue: "CPU últimos minutos",
        })}
        subtitle={t("admin.systemCharts.cpuSubtitle", {
          defaultValue: "Carga del host, ventana de ~1 h en el cliente.",
        })}
        empty={empty}
        emptyText={t("admin.systemCharts.collecting", {
          defaultValue: "Recogiendo datos…",
        })}
        height={180}
      >
        <AreaTimeline
          data={cpuData}
          xKey="label"
          yKey="value"
          color="var(--color-accent)"
          unit="%"
          yDomain={[0, 100]}
          formatY={(v) => `${v.toFixed(1)}%`}
        />
      </ChartCard>
      <ChartCard
        icon={MemoryStick}
        title={t("admin.systemCharts.ramTitle", {
          defaultValue: "RAM últimos minutos",
        })}
        subtitle={t("admin.systemCharts.ramSubtitle", {
          defaultValue: "% del total. Sube con scans y transcodes activos.",
        })}
        empty={empty}
        emptyText={t("admin.systemCharts.collecting", {
          defaultValue: "Recogiendo datos…",
        })}
        height={180}
      >
        <AreaTimeline
          data={ramData}
          xKey="label"
          yKey="value"
          color="var(--color-success)"
          unit="%"
          yDomain={[0, 100]}
          formatY={(v) => `${v.toFixed(1)}%`}
        />
      </ChartCard>
    </div>
  );
}

// ─── Infra row (Storage + Database + Connection) ───────────────────

export function InfraRow({ stats }: { stats: SystemStats }) {
  const { t } = useTranslation();
  const s = stats.storage;
  const dbBytes = stats.database.size_bytes;
  const imageBytes = s?.image_dir_bytes ?? 0;
  const transcodeBytes = s?.transcode_cache_bytes ?? 0;
  const total = imageBytes + transcodeBytes + dbBytes;
  const denom = Math.max(imageBytes, transcodeBytes, dbBytes, 1);
  return (
    <div className="grid grid-cols-1 gap-3">
      <InfraCard
        icon={HardDrive}
        title={t("admin.system.sectionStorage", {
          defaultValue: "Almacenamiento",
        })}
        trailing={formatBytes(total)}
      >
        <StorageBars
          rows={[
            {
              label: t("admin.system.imageDir", {
                defaultValue: "Imágenes",
              }),
              bytes: imageBytes,
              path: s?.image_dir_path,
            },
            {
              label: t("admin.system.transcodeCache", {
                defaultValue: "Caché de transcodificación",
              }),
              bytes: transcodeBytes,
              path: s?.transcode_cache_path,
            },
            {
              label: t("admin.system.databaseSize", {
                defaultValue: "Base de datos",
              }),
              bytes: dbBytes,
              path: stats.database.path,
            },
          ]}
          denom={denom}
        />
      </InfraCard>
    </div>
  );
}

function InfraCard({
  icon: Icon,
  title,
  trailing,
  children,
}: {
  icon: React.ComponentType<{ className?: string }>;
  title: string;
  trailing?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <GlassPanel className="flex h-full min-w-0 flex-col gap-3 p-4">
      <header className="flex items-baseline justify-between gap-3">
        <div className="flex items-center gap-2 text-text-muted">
          <Icon className="size-3.5" />
          <span className="text-[10px] font-medium uppercase tracking-wider">
            {title}
          </span>
        </div>
        {trailing && (
          <span className="text-xs tabular-nums text-text-secondary">
            {trailing}
          </span>
        )}
      </header>
      {children}
    </GlassPanel>
  );
}

function StorageBars({
  rows,
  denom,
}: {
  rows: { label: string; bytes: number; path?: string }[];
  denom: number;
}) {
  return (
    <ul className="flex flex-col gap-2.5 text-xs">
      {rows.map((r) => {
        const pct = denom > 0 ? (r.bytes / denom) * 100 : 0;
        return (
          <li key={r.label} className="flex flex-col gap-1">
            <div className="flex items-baseline justify-between gap-2">
              <span className="font-medium text-text-primary truncate">
                {r.label}
              </span>
              <span className="tabular-nums text-text-secondary">
                {formatBytes(r.bytes)}
              </span>
            </div>
            <div className="h-1 w-full overflow-hidden rounded-full bg-bg-elevated">
              <div
                className="h-full bg-accent transition-all"
                style={{ width: `${pct}%` }}
              />
            </div>
            {r.path && (
              <span
                className="font-mono text-[10px] text-text-muted truncate"
                title={r.path}
              >
                {r.path}
              </span>
            )}
          </li>
        );
      })}
    </ul>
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
          tone="neutral"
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
          tone="neutral"
        />
        <KpiTile
          label={t("admin.systemRuntime.goroutines", {
            defaultValue: "Goroutines",
          })}
          icon={Users}
          value={r.goroutines.toLocaleString()}
          hint={`${r.cpu_count} CPU · ${r.os}/${r.arch}`}
          tone="neutral"
        />
      </div>
    </section>
  );
}
