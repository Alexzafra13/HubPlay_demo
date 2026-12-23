import { Cpu, MemoryStick, MonitorPlay, RefreshCw, Zap } from "lucide-react";
import { useSystemStats } from "@/api/hooks";
import { usePeers } from "@/api/hooks/federation";
import type { SystemStats } from "@/api/types";
import { Button, EmptyState, Spinner } from "@/components/common";
import { UpdateBanner } from "@/components/admin/UpdateBanner";
import { AdminPageHeader } from "../AdminPageHeader";
import { AdminBlock } from "@/components/admin/AdminCard";
import {
  HealthPill,
  type HealthTone,
} from "@/components/admin/dashboard/HealthPill";
import { KpiTile } from "@/components/admin/dashboard/KpiTile";
import { useTranslation } from "react-i18next";
import { useCan } from "@/hooks/useCan";
import { formatBytes } from "@/utils/formatBytes";
import { formatUptime } from "@/utils/formatUptime";
import { type MetricsSample, useMetricsHistory } from "./useMetricsHistory";
import { HostChartsRow, InfraRow, RuntimeRow } from "./SystemStatusRows";

// Estado — cómo está el servidor ahora: identidad, avisos, uso y discos. El
// histórico (1 h) lo guarda el navegador; para más, /metrics + Grafana.

const REFETCH_MS = 30_000;

function formatServerTime(iso: string): string {
  if (!iso) return "—";
  return new Date(iso).toLocaleTimeString();
}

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
          <Button
            variant="secondary"
            size="sm"
            onClick={() => refetch()}
            isLoading={isFetching}
          >
            <RefreshCw className="size-3.5" aria-hidden="true" />
            {isFetching
              ? t("admin.system.refreshing")
              : t("admin.system.refresh")}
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
        title={t("admin.system.sectionStorage", {
          defaultValue: "Almacenamiento",
        })}
      >
        <InfraRow stats={stats} />
      </AdminBlock>
      {/* Go runtime internals are for troubleshooting, not for running
          the server day to day: folded at the bottom. */}
      <details className="group mt-10 rounded-(--radius-md) border border-border">
        <summary className="flex cursor-pointer list-none items-center justify-between gap-3 px-4 py-3 text-sm [&::-webkit-details-marker]:hidden">
          <span>
            <span className="font-medium text-text-primary">
              {t("admin.systemRuntime.diagTitle", {
                defaultValue: "Diagnóstico del proceso",
              })}
            </span>
            <span className="ml-2 text-text-muted">
              {t("admin.systemRuntime.diagHint", {
                defaultValue:
                  "Memoria y goroutines de HubPlay. Útil si algo va lento.",
              })}
            </span>
          </span>
          <span
            aria-hidden="true"
            className="text-text-muted transition-transform group-open:rotate-180"
          >
            ▾
          </span>
        </summary>
        <div className="border-t border-border p-4">
          <RuntimeRow stats={stats} history={history} />
        </div>
      </details>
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
  if (
    stats.ffmpeg.hw_accel_selected &&
    stats.ffmpeg.hw_accel_selected !== "none"
  ) {
    hostBits.push(stats.ffmpeg.hw_accel_selected.toUpperCase());
  }
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <span
        aria-hidden
        className="size-2 rounded-full"
        style={{
          background: allHealthy
            ? "var(--color-success)"
            : "var(--color-error)",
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
  const isOwner = useCan("is_owner"); // los servidores amigos son solo suyos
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
      {isOwner && <FederationPill />}
      <HealthPill
        label={t("admin.system.baseURL", { defaultValue: "URL pública" })}
        tone={stats.server.base_url ? "success" : "warning"}
        detail={stats.server.base_url || t("admin.system.baseURLUnset")}
      />
    </section>
  );
}

function FederationPill() {
  const { t } = useTranslation();
  const peers = usePeers();
  const paired = (peers.data ?? []).filter((p) => p.status === "paired").length;
  let tone: HealthTone = paired > 0 ? "success" : "neutral";
  let detail =
    paired === 0
      ? t("admin.systemHealth.federationNoPeers", { defaultValue: "Sin peers emparejados" })
      : t("admin.systemHealth.federationPaired", { defaultValue: "{{n}} peers emparejados", n: paired });
  if (peers.isLoading) {
    detail = "…";
  } else if (peers.error) {
    tone = "warning";
    detail = peers.error.message;
  }
  return (
    <HealthPill
      label={t("admin.federation.title", { defaultValue: "Federation" })}
      tone={tone}
      detail={detail}
      trailing={paired > 0 ? String(paired) : undefined}
    />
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

  return (
    <section
      aria-label={t("admin.systemKpi.title", { defaultValue: "Resumen" })}
      className="grid grid-cols-2 gap-3 lg:grid-cols-4"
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
    </section>
  );
}
