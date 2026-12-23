import { useTranslation } from "react-i18next";
import { useMutation } from "@tanstack/react-query";
import { useSaveAdminDatabase, useTestAdminDatabase } from "@/api/hooks";
import type { DatabaseDriver } from "@/api/types";
import { Badge, MutationError, Spinner } from "@/components/common";

/** Con el Postgres del docker-compose: probar, guardar y reiniciar en un
 *  toque, sin ver ningún DSN. */
export function OneClickPicker({
  liveDriver,
  livePath,
  onSaved,
}: {
  liveDriver: DatabaseDriver;
  livePath: string;
  onSaved: (restartScheduled: boolean) => void;
}) {
  const { t } = useTranslation();
  const test = useTestAdminDatabase();
  const save = useSaveAdminDatabase();
  const apply = useMutation<{ restart_scheduled: boolean }, Error, DatabaseDriver>({
    mutationFn: async (target) => {
      const req =
        target === "sqlite"
          ? { driver: target, path: livePath || "/config/hubplay.db" }
          : { driver: target, use_bundled: true };
      const res = await test.mutateAsync(req);
      if (!res.ok) throw new Error(res.error ?? t("admin.database.testFailed"));
      return save.mutateAsync({ ...req, restart: true });
    },
    onSuccess: (res) => onSaved(res.restart_scheduled),
  });
  const card = (driver: DatabaseDriver, label: string, description: string) => (
    <OneClickCard
      label={label}
      description={description}
      active={liveDriver === driver}
      busy={apply.isPending && apply.variables === driver}
      disabled={apply.isPending}
      onPick={() => apply.mutate(driver)}
      t={t}
    />
  );
  return (
    <div className="flex flex-col gap-2">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {card("sqlite", "SQLite", t("admin.database.sqliteHint"))}
        {card("postgres", "PostgreSQL", t("admin.database.bundledHint"))}
      </div>
      <MutationError of={[apply]} />
    </div>
  );
}

// OneClickCard is a radio-like card the operator clicks to apply a
// preset driver. Visual cue: active driver gets the accent border
// and a "actual" badge so picking the same one again is obviously a
// no-op.
function OneClickCard({
  label,
  description,
  active,
  busy,
  disabled,
  onPick,
  t,
}: {
  label: string;
  description: string;
  active: boolean;
  busy: boolean;
  disabled: boolean;
  onPick: () => void;
  t: (key: string) => string;
}) {
  return (
    <button
      type="button"
      onClick={onPick}
      disabled={disabled || active}
      aria-pressed={active}
      className={[
        "flex flex-col items-start gap-1 rounded-(--radius-md) border p-4 text-left transition-colors",
        active
          ? "border-accent bg-accent/5"
          : "border-border bg-bg-card hover:border-accent/50 disabled:opacity-50",
      ].join(" ")}
    >
      <div className="flex w-full items-center justify-between">
        <span className="font-medium text-text-primary">{label}</span>
        {active && (
          <Badge variant="success">{t("admin.database.activeNow")}</Badge>
        )}
        {busy && <Spinner size="sm" />}
      </div>
      <p className="text-xs text-text-muted">{description}</p>
    </button>
  );
}
