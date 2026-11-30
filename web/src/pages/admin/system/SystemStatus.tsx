import { useEffect, useRef, useState } from "react";
import {
  Box,
  Cpu,
  Database,
  HardDrive,
  MemoryStick,
  MonitorPlay,
  Network,
  RefreshCw,
  Users,
  Zap,
} from "lucide-react";
import {
  useSystemStats,
} from "@/api/hooks";
import { usePeers } from "@/api/hooks/federation";
import type {
  SystemStats,
} from "@/api/types";
import {
  Button,
  CopyToClipboardButton,
  EmptyState,
  Spinner,
} from "@/components/common";
import { UpdateBanner } from "@/components/admin/UpdateBanner";
import { AdminBlock, AdminPageHeader } from "../AdminPageHeader";
import { AreaTimeline } from "@/components/admin/dashboard/AreaTimeline";
import { ChartCard } from "@/components/admin/dashboard/ChartCard";
import {
  HealthPill,
  type HealthTone,
} from "@/components/admin/dashboard/HealthPill";
import { KpiTile } from "@/components/admin/dashboard/KpiTile";
import { useTranslation } from "react-i18next";

// SystemStatus — admin "Sistema" page, rediseño bento.
//
// Layout top-to-bottom:
//
//   1. IdentityStrip      — quien soy + version + uptime + hardware
//   2. HealthStrip        — pills horizontales: DB · FFmpeg · Federation · URL
//   3. KpiRow             — 5 tiles uniformes: CPU · RAM · GPU · Sessions · Bibliotecas
//   4. HostChartsRow      — 2 area charts (CPU 1h + RAM 1h) lado a lado
//   5. ActiveSessionsList — tabla full-width (queda como estaba)
//   6. ActivityRow        — bar chart de minutos vistos 14d + lista top items 7d
//   7. InfraRow           — 3 cards: Storage, Database, Connection
//   8. RuntimeSection     — 3 tiles del proceso Go (compacto)
//   9. SettingsSection    — editor runtime
//  10. AdvancedSection    — collapsibles: logs, backup, db, auth keys
//
// El refetch de stats es 30 s; el ring buffer cliente captura un
// sample por refetch -> ~120 samples en 1 h. Para historicos largos
// (24h/7d) el operador puede activar /metrics + Grafana externo
// (hubplay.yaml -> observability.metrics_enabled, default true).

const REFETCH_MS = 30_000;

// ─── Helpers ────────────────────────────────────────────────────────

function formatUptime(seconds: number): string {
  if (!seconds || seconds < 0) return "—";
  const days = Math.floor(seconds / 86_400);
  const hours = Math.floor((seconds % 86_400) / 3600);
  const minutes = Math.floor((seconds % 3600) / 60);
  const parts: string[] = [];
  if (days > 0) parts.push(`${days}d`);
  if (hours > 0 || days > 0) parts.push(`${hours}h`);
  parts.push(`${minutes}m`);
  return parts.join(" ");
}

function formatBytes(n: number): string {
  if (!n || n <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return i <= 1 ? `${Math.round(v)} ${units[i]}` : `${v.toFixed(1)} ${units[i]}`;
}

function formatServerTime(iso: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleTimeString();
}

// ─── Metrics ring buffer ────────────────────────────────────────────

interface MetricsSample {
  ts: number;
  sessions: number;
  memMb: number;
  cpuPercent: number;
  ramPercent: number;
}

const MAX_SAMPLES = 120; // ≈ 1 h at 30 s cadence

function useMetricsHistory(
  stats: SystemStats | undefined,
  dataUpdatedAt: number,
): MetricsSample[] {
  const [samples, setSamples] = useState<MetricsSample[]>([]);
  const lastTsRef = useRef(0);

  useEffect(() => {
    if (!stats || dataUpdatedAt === 0 || dataUpdatedAt === lastTsRef.current) {
      return;
    }
    lastTsRef.current = dataUpdatedAt;
    setSamples((prev) => {
      const ramTotal = stats.host?.ram_total_bytes ?? 0;
      const ramUsed = stats.host?.ram_used_bytes ?? 0;
      const next = prev.concat({
        ts: dataUpdatedAt,
        sessions: stats.streaming.transcode_sessions_active,
        memMb: stats.runtime.memory_alloc_mb,
        cpuPercent: stats.host?.cpu_percent ?? 0,
        ramPercent: ramTotal > 0 ? Math.min(100, (ramUsed / ramTotal) * 100) : 0,
      });
      return next.length > MAX_SAMPLES ? next.slice(-MAX_SAMPLES) : next;
    });
  }, [stats, dataUpdatedAt]);

  return samples;
}

// ─── Page ──────────────────────────────────────────────────────────

export default function SystemStatus() {
  const { t } = useTranslation();
  const {
    data: stats,
    isLoading,
    isFetching,
    error,
    dataUpdatedAt,
    refetch,
  } = useSystemStats({ refetchInterval: REFETCH_MS });
  const history = useMetricsHistory(stats, dataUpdatedAt);

  if (isLoading) {
    return (
      <div className="flex justify-center py-16">
        <Spinner size="lg" />
      </div>
    );
  }

  if (error || !stats) {
    return (
      <EmptyState
        title={t("admin.system.unreachable")}
        description={error?.message ?? t("admin.system.unableToReach")}
        action={
          <Button onClick={() => refetch()} isLoading={isFetching}>
            {t("admin.system.refresh")}
          </Button>
        }
      />
    );
  }

  return (
    <div>
      <AdminPageHeader
        section="status"
        actions={
          <Button variant="secondary" size="sm" onClick={() => refetch()} isLoading={isFetching}>
            <RefreshCw className="size-3.5" aria-hidden="true" />
            {isFetching ? t("admin.system.refreshing") : t("admin.system.refresh")}
          </Button>
        }
      />
      <div className="flex flex-col gap-6">
        <IdentityStrip stats={stats} dataUpdatedAt={dataUpdatedAt} />
        <UpdateBanner />
        <HealthStrip stats={stats} />
        <KpiRow stats={stats} history={history} />
        <HostChartsRow history={history} />
      </div>
      <AdminBlock
        title={t("admin.system.storageTitle", { defaultValue: "Almacenamiento y conexión" })}
      >
        <InfraRow stats={stats} />
      </AdminBlock>
      <AdminBlock
        title={t("admin.systemRuntime.title", { defaultValue: "Proceso" })}
        hint={t("admin.systemRuntime.subtitle", {
          defaultValue:
            "Internals del runtime de Go. Diferente de la RAM total del host de arriba.",
        })}
      >
        <RuntimeRow stats={stats} history={history} />
      </AdminBlock>
    </div>
  );
}

// ─── Identity strip ────────────────────────────────────────────────

function IdentityStrip({
  stats,
  dataUpdatedAt,
}: {
  stats: SystemStats;
  dataUpdatedAt: number;
}) {
  const { t } = useTranslation();
  const allHealthy = stats.database.ok && stats.ffmpeg.found;
  const hostBits: string[] = [];
  if (stats.host?.cpu_model) {
    const clean = stats.host.cpu_model
      .replace(/\s+\d+-Core Processor.*$/i, "")
      .replace(/\(R\)|\(TM\)|CPU @ .*$/g, "")
      .trim();
    hostBits.push(clean);
  }
  if (stats.host?.cpu_cores_logical) {
    const p = stats.host.cpu_cores_physical;
    const l = stats.host.cpu_cores_logical;
    hostBits.push(p > 0 && p !== l ? `${p}c/${l}t` : `${l}c`);
  }
  if (stats.ffmpeg.hw_accel_selected && stats.ffmpeg.hw_accel_selected !== "none") {
    hostBits.push(stats.ffmpeg.hw_accel_selected.toUpperCase());
  }
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <span
        aria-hidden
        className="size-2 rounded-full"
        style={{
          background: allHealthy ? "var(--color-success)" : "var(--color-error)",
        }}
      />
      <span className="font-semibold text-text-primary">
        HubPlay {stats.server.version}
      </span>
      {stats.server.commit && stats.server.commit !== "none" && (
        <span
          className="text-text-muted font-mono text-xs"
          title={
            stats.server.build_date && stats.server.build_date !== "unknown"
              ? `build ${stats.server.build_date}`
              : undefined
          }
        >
          ({stats.server.commit})
        </span>
      )}
      <span className="text-text-muted">·</span>
      <span className="text-text-secondary">
        {t("admin.summary.uptime", {
          uptime: formatUptime(stats.server.uptime_seconds),
        })}
      </span>
      {hostBits.length > 0 && (
        <>
          <span className="text-text-muted">·</span>
          <span
            className="text-text-secondary truncate max-w-[40ch]"
            title={stats.host?.cpu_model}
          >
            {hostBits.join(" · ")}
          </span>
        </>
      )}
      <span className="text-text-muted">·</span>
      <span className="text-text-secondary tabular-nums">
        {formatServerTime(stats.server.server_time)} {stats.server.timezone}
      </span>
      {dataUpdatedAt > 0 && (
        <span className="ml-auto text-xs text-text-muted">
          {t("admin.system.updated", {
            time: new Date(dataUpdatedAt).toLocaleTimeString(),
          })}
        </span>
      )}
    </div>
  );
}

// ─── Health strip ───────────────────────────────────────────────────
//
// Cuatro pills horizontales con el estado de los subsistemas que
// pueden romperse. Sustituye al HealthSection antiguo (lista de 3
// filas full-width que ocupaba muchisimo para 3 booleans).

function HealthStrip({ stats }: { stats: SystemStats }) {
  const { t } = useTranslation();
  const peers = usePeers();
  const pairedCount = (peers.data ?? []).filter(
    (p) => p.status === "paired",
  ).length;
  const peersTone: HealthTone =
    peers.isLoading
      ? "neutral"
      : peers.error
        ? "warning"
        : pairedCount > 0
          ? "success"
          : "neutral";

  return (
    <section
      className="flex flex-wrap items-center gap-2"
      aria-label={t("admin.systemHealth.title", { defaultValue: "Estado" })}
    >
      <HealthPill
        label={t("admin.system.database", { defaultValue: "Base de datos" })}
        tone={stats.database.ok ? "success" : "error"}
        detail={
          stats.database.ok
            ? `${stats.database.path} · ${formatBytes(stats.database.size_bytes)}`
            : (stats.database.error ?? t("admin.system.degraded"))
        }
      />
      <HealthPill
        label="FFmpeg"
        tone={stats.ffmpeg.found ? "success" : "error"}
        detail={
          stats.ffmpeg.found
            ? `${stats.ffmpeg.path}`
            : t("admin.system.ffmpegMissing")
        }
      />
      <HealthPill
        label={t("admin.federation.title", { defaultValue: "Federation" })}
        tone={peersTone}
        detail={
          peers.isLoading
            ? "…"
            : peers.error
              ? String(peers.error)
              : pairedCount === 0
                ? t("admin.systemHealth.federationNoPeers", {
                    defaultValue: "Sin peers emparejados",
                  })
                : t("admin.systemHealth.federationPaired", {
                    defaultValue: "{{n}} peers emparejados",
                    n: pairedCount,
                  })
        }
        trailing={pairedCount > 0 ? String(pairedCount) : undefined}
      />
      <HealthPill
        label={t("admin.system.baseURL", { defaultValue: "URL pública" })}
        tone={stats.server.base_url ? "success" : "warning"}
        detail={stats.server.base_url || t("admin.system.baseURLUnset")}
      />
    </section>
  );
}

// ─── KPI row ────────────────────────────────────────────────────────
//
// 5 tiles uniformes. El user pidio explicitamente "muchos
// contenedores cogen todo el ancho y se quedan muy grande para
// lo que ofrecen" — los KPIs son la respuesta directa.

function KpiRow({
  stats,
  history,
}: {
  stats: SystemStats;
  history: MetricsSample[];
}) {
  const { t } = useTranslation();
  const cpuPct = stats.host?.cpu_percent ?? 0;
  const ramTotal = stats.host?.ram_total_bytes ?? 0;
  const ramUsed = stats.host?.ram_used_bytes ?? 0;
  const ramRatio = ramTotal > 0 ? ramUsed / ramTotal : 0;
  const sessionsMax = stats.streaming.transcode_sessions_max;
  const sessionsActive = stats.streaming.transcode_sessions_active;
  const sessionsRatio =
    sessionsMax > 0 ? Math.min(1, sessionsActive / sessionsMax) : undefined;

  // Storage: usamos image + transcode + DB como aproximacion a "lo
  // que HubPlay ocupa". Si quisieramos disk-total-vs-free habria
  // que añadirlo en /admin/system/stats (futuro).
  const storageUsed =
    (stats.storage?.image_dir_bytes ?? 0) +
    (stats.storage?.transcode_cache_bytes ?? 0) +
    stats.database.size_bytes;

  const itemsTotal = stats.libraries?.items_total ?? 0;
  const librariesCount = stats.libraries?.total ?? 0;

  return (
    <section
      aria-label={t("admin.systemKpi.title", { defaultValue: "Resumen" })}
      className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5"
    >
      <KpiTile
        label={t("admin.systemHost.cpu", { defaultValue: "CPU" })}
        icon={Cpu}
        value={cpuPct.toFixed(1)}
        unit="%"
        ratio={cpuPct / 100}
        sparkline={history.map((h) => h.cpuPercent)}
      />
      <KpiTile
        label={t("admin.systemHost.ram", { defaultValue: "RAM" })}
        icon={MemoryStick}
        value={formatBytes(ramUsed)}
        unit={`/ ${formatBytes(ramTotal)}`}
        ratio={ramRatio}
        sparkline={history.map((h) => h.ramPercent)}
      />
      <KpiTile
        label={t("admin.systemHost.gpu", { defaultValue: "GPU" })}
        icon={Zap}
        value={
          stats.ffmpeg.hw_accel_selected &&
          stats.ffmpeg.hw_accel_selected !== "none"
            ? stats.ffmpeg.hw_accel_selected.toUpperCase()
            : "—"
        }
        hint={
          stats.ffmpeg.hw_accel_fallback_reason
            ? t("admin.systemHost.gpuFallback", {
                defaultValue:
                  "Aceleración detectada pero su verificación falló — transcodificando por CPU",
              })
            : stats.host?.gpu_model
              ? stats.host.gpu_model
              : stats.ffmpeg.hw_accel_enabled
                ? t("admin.systemHost.gpuSoftware", {
                    defaultValue: "Sin GPU dedicada",
                  })
                : t("admin.system.hwAccelDisabledLabel")
        }
        tone={
          stats.ffmpeg.hw_accel_enabled &&
          stats.ffmpeg.hw_accel_selected &&
          stats.ffmpeg.hw_accel_selected !== "none"
            ? "success"
            : stats.ffmpeg.hw_accel_fallback_reason
              ? "warning"
              : "neutral"
        }
      />
      <KpiTile
        label={t("admin.systemKpi.sessions", { defaultValue: "Sesiones" })}
        icon={MonitorPlay}
        value={sessionsActive}
        unit={sessionsMax > 0 ? `/ ${sessionsMax}` : undefined}
        ratio={sessionsRatio}
        sparkline={history.map((h) => h.sessions)}
        hint={
          sessionsMax > 0
            ? t("admin.systemKpi.sessionsHint", {
                defaultValue: "{{a}} activas · {{m}} max",
                a: sessionsActive,
                m: sessionsMax,
              })
            : t("admin.systemKpi.sessionsUnlimitedHint", {
                defaultValue: "Sin límite configurado",
              })
        }
      />
      <KpiTile
        label={t("admin.systemKpi.library", { defaultValue: "Biblioteca" })}
        icon={Box}
        value={itemsTotal.toLocaleString()}
        unit={t("admin.systemKpi.items", { defaultValue: "items" })}
        hint={
          librariesCount > 0
            ? t("admin.systemKpi.libraries", {
                defaultValue: "{{n}} bibliotecas · {{size}} en disco",
                n: librariesCount,
                size: formatBytes(storageUsed),
              })
            : t("admin.systemKpi.libraryEmpty", {
                defaultValue: "Sin bibliotecas configuradas",
              })
        }
        tone="neutral"
      />
    </section>
  );
}

// ─── Host charts row (CPU + RAM) ────────────────────────────────────
//
// Dos area charts grandes lado a lado para que el operador vea
// tendencia de la ultima hora de un vistazo. Empty state hasta
// que el ring buffer junta 2+ samples.

function HostChartsRow({ history }: { history: MetricsSample[] }) {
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

function InfraRow({ stats }: { stats: SystemStats }) {
  const { t } = useTranslation();
  const s = stats.storage;
  const dbBytes = stats.database.size_bytes;
  const imageBytes = s?.image_dir_bytes ?? 0;
  const transcodeBytes = s?.transcode_cache_bytes ?? 0;
  const total = imageBytes + transcodeBytes + dbBytes;
  const denom = Math.max(imageBytes, transcodeBytes, dbBytes, 1);
  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-3">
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
      <InfraCard
        icon={Database}
        title={t("admin.systemInfra.databaseTitle", {
          defaultValue: "Base de datos",
        })}
      >
        <dl className="flex flex-col gap-2 text-xs">
          <InfraRowKV
            label={t("admin.systemInfra.dbStatus", { defaultValue: "Estado" })}
            value={
              <HealthPill
                label={stats.database.ok ? "OK" : "FALLO"}
                tone={stats.database.ok ? "success" : "error"}
              />
            }
          />
          <InfraRowKV
            label={t("admin.systemInfra.dbSize", { defaultValue: "Tamaño" })}
            value={formatBytes(dbBytes)}
            mono
          />
          <InfraRowKV
            label={t("admin.systemInfra.dbPath", { defaultValue: "Ruta" })}
            value={stats.database.path}
            mono
            truncate
          />
        </dl>
      </InfraCard>
      <InfraCard
        icon={Network}
        title={t("admin.systemInfra.networkTitle", {
          defaultValue: "Conexión",
        })}
      >
        <dl className="flex flex-col gap-2 text-xs">
          <InfraRowKV
            label={t("admin.system.bindAddress", {
              defaultValue: "Bind address",
            })}
            value={stats.server.bind_address || "—"}
            mono
          />
          {stats.server.mdns_url && (
            <InfraRowKV
              label={t("admin.system.mdnsURL", {
                defaultValue: "LAN (mDNS)",
              })}
              value={
                <span className="inline-flex items-center gap-1.5 min-w-0">
                  <span className="truncate">{stats.server.mdns_url}</span>
                  <CopyToClipboardButton
                    value={stats.server.mdns_url}
                    label={t("admin.system.copyMdnsURL", {
                      defaultValue: "Copiar URL de la LAN",
                    })}
                  />
                </span>
              }
              mono
              truncate
            />
          )}
          <InfraRowKV
            label={t("admin.system.baseURL", {
              defaultValue: "URL pública",
            })}
            value={stats.server.base_url || "—"}
            mono
            truncate
          />
          <InfraRowKV
            label="FFmpeg"
            value={stats.ffmpeg.found ? stats.ffmpeg.path : "—"}
            mono
            truncate
          />
        </dl>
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
    <div className="flex h-full min-w-0 flex-col gap-3 rounded-[--radius-lg] border border-border bg-bg-card p-4">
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
    </div>
  );
}

function InfraRowKV({
  label,
  value,
  mono,
  truncate,
}: {
  label: string;
  value: React.ReactNode;
  mono?: boolean;
  truncate?: boolean;
}) {
  return (
    <div className="flex items-baseline justify-between gap-3 min-w-0">
      <dt className="flex-none text-text-muted">{label}</dt>
      <dd
        className={[
          "min-w-0 text-text-secondary text-right",
          mono ? "font-mono" : "",
          truncate ? "truncate" : "break-all",
        ].join(" ")}
      >
        {value}
      </dd>
    </div>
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

function RuntimeRow({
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
