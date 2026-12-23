import { useTranslation } from "react-i18next";
import { useAdminDatabase } from "@/api/hooks";
import { AdminCard } from "@/components/admin/AdminCard";
import { Badge, Spinner } from "@/components/common";

/** Qué motor se usa ahora y cómo de ocupada está la conexión. */
export function EngineStatus() {
  const { t } = useTranslation();
  const status = useAdminDatabase();
  const isPostgres = status.data?.driver === "postgres";

  return (
    <AdminCard
      title={t("admin.database.engineTitle", {
        defaultValue: "Motor actual",
      })}
      description={t("admin.database.engineHint", {
        defaultValue:
          "Dónde guarda HubPlay todos sus datos y cómo de ocupada está la conexión.",
      })}
    >
      {status.isLoading ? (
        <Spinner size="sm" />
      ) : status.data ? (
        <dl className="grid grid-cols-1 gap-3 text-sm sm:grid-cols-2">
          <div>
            <dt className="text-text-muted">
              {t("admin.database.activeDriver")}
            </dt>
            <dd className="mt-1">
              <Badge
                variant={isPostgres ? "success" : "default"}
              >
                {isPostgres ? "PostgreSQL" : "SQLite"}
              </Badge>
            </dd>
          </div>
          <div>
            <dt className="text-text-muted">
              {isPostgres
                ? t("admin.database.dsn")
                : t("admin.database.path")}
            </dt>
            <dd className="mt-1 break-all font-mono text-xs text-text-primary">
              {isPostgres ? status.data.dsn_redacted : status.data.path}
            </dd>
          </div>
          <div>
            <dt className="text-text-muted">
              {t("admin.database.poolUsage")}
            </dt>
            <dd className="mt-1 text-text-primary">
              {status.data.pool.in_use}/{status.data.pool.max_open}{" "}
              <span className="text-text-muted">
                ({status.data.pool.idle} {t("admin.database.poolIdle")})
              </span>
            </dd>
          </div>
          <div>
            <dt className="text-text-muted">
              {t("admin.database.poolWaits")}
            </dt>
            <dd className="mt-1 text-text-primary">
              {status.data.pool.wait_count} (
              {status.data.pool.wait_duration_ms} ms)
            </dd>
          </div>
        </dl>
      ) : (
        <p className="text-sm text-text-muted">{t("common.loadErrorTitle")}</p>
      )}
    </AdminCard>
  );
}
