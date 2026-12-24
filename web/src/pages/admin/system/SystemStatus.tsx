import { RefreshCw } from "lucide-react";
import { useAdminStorageDisks, useSystemStats } from "@/api/hooks";
import { usePeers } from "@/api/hooks/federation";
import type { SystemStats } from "@/api/types";
import { Button, EmptyState, Spinner } from "@/components/common";
import { UpdateBanner } from "@/components/admin/UpdateBanner";
import { AdminPageHeader } from "../AdminPageHeader";
import {
  HealthPill,
  type HealthTone,
} from "@/components/admin/dashboard/HealthPill";
import { Ring } from "@/components/admin/dashboard/Ring";
import { fullestDisk } from "@/components/admin/dashboard/fullestDisk";
import { GlassPanel } from "@/components/common/GlassPanel";
import { useTranslation } from "react-i18next";
import { useCan } from "@/hooks/useCan";
import { formatBytes } from "@/utils/formatBytes";
import { formatUptime } from "@/utils/formatUptime";
import { useMetricsHistory } from "./useMetricsHistory";
import { HostChartsRow, RuntimeRow, StorageLine } from "./SystemStatusRows";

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
        <UsageRings stats={stats} />
        <HostChartsRow history={history} />
        <StorageLine stats={stats} />
      </div>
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
      <GpuPill stats={stats} />
      {isOwner && <FederationPill />}
      <HealthPill
        label={t("admin.system.baseURL", { defaultValue: "URL pública" })}
        tone={stats.server.base_url ? "success" : "warning"}
        detail={stats.server.base_url || t("admin.system.baseURLUnset")}
      />
    </section>
  );
}

function GpuPill({ stats }: { stats: SystemStats }) {
  const { t } = useTranslation();
  const { hw_accel_enabled, hw_accel_selected, hw_accel_fallback_reason } = stats.ffmpeg;
  const working = hw_accel_enabled && !!hw_accel_selected && hw_accel_selected !== "none";
  return (
    <HealthPill
      label={t("admin.systemHost.gpu")}
      tone={working ? "success" : hw_accel_fallback_reason ? "warning" : "neutral"}
      detail={
        hw_accel_fallback_reason
          ? t("admin.systemHost.gpuFallback")
          : stats.host?.gpu_model ||
            t(hw_accel_enabled ? "admin.systemHost.gpuSoftware" : "admin.system.hwAccelDisabledLabel")
      }
      trailing={working ? hw_accel_selected.toUpperCase() : undefined}
    />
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

// ─── Anillos ────────────────────────────────────────────────────────

function UsageRings({ stats }: { stats: SystemStats }) {
  const { t, i18n } = useTranslation();
  const { data: storage } = useAdminStorageDisks();
  const percent = (ratio: number) =>
    ratio.toLocaleString(i18n.language, { style: "percent", maximumFractionDigits: 0 });
  const usage = (used: number, total: number) =>
    t("admin.systemRings.usage", { used: formatBytes(used), total: formatBytes(total) });

  const cpu = (stats.host?.cpu_percent ?? 0) / 100;
  const cores = stats.host?.cpu_cores_logical ?? 0;
  const ramUsed = stats.host?.ram_used_bytes ?? 0;
  const ramTotal = stats.host?.ram_total_bytes ?? 0;
  const ram = ramTotal > 0 ? ramUsed / ramTotal : 0;
  const disks = storage?.disks ?? [];
  const disk = fullestDisk(disks);
  // Los canales de TV tienen su propio tope: el anillo es el del más apurado.
  const { transcode_sessions_active, transcode_sessions_max, channel_transcodes_active, channel_transcodes_max } =
    stats.streaming;
  const load = (active: number, max: number) => (max > 0 ? active / max : 0);

  return (
    <GlassPanel className="p-5">
      <ul
        aria-label={t("admin.systemRings.title")}
        className="grid grid-cols-2 gap-x-4 gap-y-6 sm:grid-cols-4"
      >
        <Ring
          label={t("admin.systemHost.cpu")}
          value={percent(cpu)}
          detail={t("admin.systemRings.threads", { count: cores })}
          ratio={cpu}
        />
        <Ring
          label={t("admin.systemHost.ram")}
          value={percent(ram)}
          detail={usage(ramUsed, ramTotal)}
          ratio={ram}
        />
        {disk && (
          <Ring
            label={t(disks.length > 1 ? "admin.systemRings.fullestDisk" : "admin.systemRings.disk")}
            value={percent(disk.ratio)}
            detail={usage(disk.used_bytes, disk.total_bytes)}
            ratio={disk.ratio}
          />
        )}
        <Ring
          label={t("admin.systemRings.conversions")}
          value={String(transcode_sessions_active + channel_transcodes_active)}
          detail={
            channel_transcodes_active > 0
              ? t("admin.systemRings.conversionsLiveTV", { count: channel_transcodes_active })
              : transcode_sessions_max > 0
                ? t("admin.systemRings.conversionsMax", { max: transcode_sessions_max })
                : t("admin.systemRings.conversionsUnlimited")
          }
          ratio={Math.max(
            load(transcode_sessions_active, transcode_sessions_max),
            load(channel_transcodes_active, channel_transcodes_max),
          )}
        />
      </ul>
    </GlassPanel>
  );
}
