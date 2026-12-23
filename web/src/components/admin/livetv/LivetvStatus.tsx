import { useTranslation } from "react-i18next";
import type { HealthReport, HealthStatus } from "./health";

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
export function StatusBanner({ health }: { health: HealthReport }) {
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

export function StatsGrid({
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
