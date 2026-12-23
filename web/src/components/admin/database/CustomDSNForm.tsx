import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useSaveAdminDatabase, useTestAdminDatabase } from "@/api/hooks";
import type { AdminDatabaseTestResponse, DatabaseDriver } from "@/api/types";
import { Button, Input, MutationError, Spinner } from "@/components/common";
import { GlassPanel } from "@/components/common/GlassPanel";

export interface DatabaseForm {
  driver: DatabaseDriver;
  path: string;
  dsn: string;
}

/** Motor elegido a mano: probar la conexión y, solo si responde, guardarla. */
export function CustomDSNForm({
  form,
  onChange,
  onSaved,
}: {
  form: DatabaseForm;
  onChange: (form: DatabaseForm) => void;
  onSaved: (restartScheduled: boolean) => void;
}) {
  const { t } = useTranslation();
  const test = useTestAdminDatabase();
  const save = useSaveAdminDatabase();
  // El resultado vale para lo que se probó: si se toca el formulario deja de
  // valer. Guardar un DSN sin probar deja el servidor sin arrancar.
  const [tested, setTested] = useState<{ form: DatabaseForm; result: AdminDatabaseTestResponse } | null>(null);
  const testResult = tested?.form === form ? tested.result : null;

  const request = {
    driver: form.driver,
    path: form.driver === "sqlite" ? form.path : undefined,
    dsn: form.driver === "postgres" ? form.dsn : undefined,
  };
  const handleTest = () => {
    setTested(null);
    test.mutate(request, { onSuccess: (result) => setTested({ form, result }) });
  };
  const handleSave = (restart: boolean) =>
    save.mutate({ ...request, restart }, { onSuccess: (res) => onSaved(res.restart_scheduled) });

  return (
    <GlassPanel className="p-4">
      <p className="mb-3 text-xs text-text-muted">
        {t("admin.database.customDSNHint")}
      </p>

      <fieldset className="mb-3 flex flex-wrap gap-2">
        <label className="flex items-center gap-2 text-sm">
          <input
            type="radio"
            name="db-driver"
            value="sqlite"
            checked={form.driver === "sqlite"}
            onChange={() => onChange({ ...form, driver: "sqlite" })}
          />
          SQLite
        </label>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="radio"
            name="db-driver"
            value="postgres"
            checked={form.driver === "postgres"}
            onChange={() => onChange({ ...form, driver: "postgres" })}
          />
          PostgreSQL
        </label>
      </fieldset>

      {form.driver === "sqlite" ? (
        <Input
          label={t("admin.database.path")}
          value={form.path}
          onChange={(e) => onChange({ ...form, path: e.target.value })}
          placeholder="/config/hubplay.db"
          spellCheck={false}
        />
      ) : (
        <Input
          label={t("admin.database.dsn")}
          value={form.dsn}
          onChange={(e) => onChange({ ...form, dsn: e.target.value })}
          placeholder="postgres://user:pass@host:5432/hubplay?sslmode=require"
          spellCheck={false}
          type="password"
        />
      )}

      <div className="mt-3 flex flex-wrap gap-2">
        <Button
          variant="secondary"
          onClick={handleTest}
          disabled={test.isPending}
        >
          {test.isPending ? <Spinner size="sm" /> : null}
          {t("admin.database.test")}
        </Button>
        <Button
          variant="secondary"
          onClick={() => handleSave(false)}
          disabled={save.isPending || !testResult?.ok}
        >
          {t("admin.database.save")}
        </Button>
        <Button
          variant="primary"
          onClick={() => handleSave(true)}
          disabled={save.isPending || !testResult?.ok}
        >
          {t("admin.database.saveAndRestart")}
        </Button>
      </div>

      <MutationError of={[test, save]} className="mt-3" />
      {testResult && (
        <div
          role="status"
          className={[
            "mt-3 rounded-(--radius-sm) px-3 py-2 text-sm",
            testResult.ok
              ? "bg-success/10 text-success"
              : "bg-error/10 text-error",
          ].join(" ")}
        >
          {testResult.ok ? (
            <span>
              ✓ {t("admin.database.testOK")}
              {testResult.server_version
                ? ` — ${testResult.server_version}`
                : ""}{" "}
              <span className="text-text-muted">
                ({testResult.duration_ms} ms)
              </span>
            </span>
          ) : (
            <span>✗ {testResult.error}</span>
          )}
        </div>
      )}
    </GlassPanel>
  );
}
