import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ShieldAlert } from "lucide-react";
import { api } from "@/api/client";
import type { AdminDatabaseMigrateEvent } from "@/api/types";
import { Button, Input, Spinner } from "@/components/common";
import { type MigrationState, applyMigrateEvent } from "./migration";

const emptyMigration: MigrationState = {
  running: false,
  table: "",
  copied: 0,
  total: 0,
  events: [],
  done: false,
};

/** Copia los datos de SQLite a un Postgres vacío, con el progreso en vivo. */
export function MigrationCard({
  hasBundled,
  dsn,
  onDsnChange,
}: {
  hasBundled: boolean;
  /** Compartido con el formulario de DSN: se escribe una vez. */
  dsn: string;
  onDsnChange: (dsn: string) => void;
}) {
  const { t } = useTranslation();
  const [migration, setMigration] = useState<MigrationState>(emptyMigration);

  const handleMigrate = async () => {
    setMigration({ ...emptyMigration, running: true });
    try {
      // Prefer the bundled DSN if available — it's the most common
      // path for a home-server operator. Custom DSN path remains as
      // a fallback (when the operator typed one in).
      const req = hasBundled
        ? { use_bundled: true, restart: false }
        : { target_dsn: dsn, restart: false };
      const res = await api.migrateDatabase(req);
      const reader = res.body?.getReader();
      if (!reader) {
        setMigration((m) => ({
          ...m,
          running: false,
          error: "stream unavailable",
        }));
        return;
      }
      const decoder = new TextDecoder();
      let buf = "";
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        const lines = buf.split("\n");
        buf = lines.pop() ?? "";
        for (const line of lines) {
          if (!line.trim()) continue;
          let ev: AdminDatabaseMigrateEvent;
          try {
            ev = JSON.parse(line) as AdminDatabaseMigrateEvent;
          } catch {
            continue;
          }
          setMigration((m) => applyMigrateEvent(m, ev));
        }
      }
      // Stream cerrado sin "done"/"error" (proxy que corta, servidor
      // caído): sin esto el panel seguía "migrando" para siempre.
      setMigration((m) =>
        m.running
          ? { ...m, running: false, error: t("admin.database.migrateCut") }
          : m,
      );
    } catch (err) {
      setMigration((m) => ({
        ...m,
        running: false,
        error: err instanceof Error ? err.message : String(err),
      }));
    }
  };

  return (
    <div className="rounded-(--radius-md) border border-warning/30 bg-warning/5 p-4">
      <header className="mb-3 flex items-start gap-2">
        <ShieldAlert className="mt-0.5 size-5 text-warning" />
        <div className="flex-1">
          <h4 className="text-sm font-semibold text-text-primary">
            {t("admin.database.migrateTitle")}
          </h4>
          <p className="text-sm text-text-muted">
            {t("admin.database.migrateSubtitle")}
          </p>
        </div>
      </header>

      <p className="mb-3 text-xs text-text-muted">
        {hasBundled
          ? t("admin.database.migrateHintBundled")
          : t("admin.database.migrateHint")}
      </p>

      {!hasBundled && (
        <Input
          label={t("admin.database.migrateTargetDSN")}
          value={dsn}
          onChange={(e) => onDsnChange(e.target.value)}
          placeholder="postgres://user:pass@host:5432/hubplay?sslmode=require"
          spellCheck={false}
          type="password"
        />
      )}

      <div className="mt-3 flex flex-wrap gap-2">
        <Button
          variant="primary"
          onClick={handleMigrate}
          disabled={migration.running || (!hasBundled && !dsn)}
        >
          {migration.running ? <Spinner size="sm" /> : null}
          {t("admin.database.migrateStart")}
        </Button>
      </div>

      {(migration.running || migration.done || migration.error) && (
        <div className="mt-4 space-y-2 text-sm">
          {migration.running && (
            <p className="text-text-primary">
              {t("admin.database.migrateInProgress")}{" "}
              <span className="font-mono text-xs">
                {migration.table}{" "}
                {migration.total > 0
                  ? `${migration.copied}/${migration.total}`
                  : ""}
              </span>
            </p>
          )}
          {migration.error && (
            <p className="text-error">✗ {migration.error}</p>
          )}
          {migration.done && !migration.error && (
            <p className="text-success">
              ✓ {t("admin.database.migrateDone")}
            </p>
          )}
          {migration.events.length > 0 && (
            <details className="text-xs text-text-muted">
              <summary className="cursor-pointer">
                {t("admin.database.migrateLog")}
              </summary>
              <pre className="mt-2 max-h-40 overflow-auto rounded bg-bg-base p-2 font-mono">
                {migration.events.join("\n")}
              </pre>
            </details>
          )}
        </div>
      )}
    </div>
  );
}
