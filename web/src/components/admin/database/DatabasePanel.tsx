import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ChevronDown, ChevronUp, RefreshCcw } from "lucide-react";
import { useAdminDatabase, useAdminDatabaseProfiles, useRestartServer } from "@/api/hooks";
import { DangerZone } from "@/components/admin/AdminCard";
import { Button, MutationError } from "@/components/common";
import { CustomDSNForm, type DatabaseForm } from "./CustomDSNForm";
import { EngineStatus } from "./EngineStatus";
import { MigrationCard } from "./MigrationCard";
import { OneClickPicker } from "./OneClickPicker";

// Motor de base de datos: ver el actual, cambiarlo (un toque si el
// docker-compose trae Postgres, o con un DSN propio) y migrar los datos de
// SQLite. Todo desde la web, sin tocar hubplay.yaml.
export function DatabasePanel() {
  const { t } = useTranslation();
  const status = useAdminDatabase();
  const profiles = useAdminDatabaseProfiles();
  const restart = useRestartServer();

  const hasBundled = profiles.data?.bundled_postgres === true;
  // Con Postgres incluido el formulario empieza plegado: casi nadie lo usa.
  const [customOpenManual, setCustomOpenManual] = useState<boolean | null>(null);
  const customOpen = customOpenManual ?? !hasBundled;

  const [form, setForm] = useState<DatabaseForm>({ driver: "sqlite", path: "", dsn: "" });
  const [banner, setBanner] = useState<string | null>(null);

  const liveDriver = status.data?.driver ?? "sqlite";
  const onSaved = (restartScheduled: boolean) =>
    setBanner(
      restartScheduled ? t("admin.database.savedAndRestarting") : t("admin.database.savedNeedsRestart"),
    );

  return (
    <div className="flex flex-col gap-6">
      <EngineStatus />

      {/* Todo esto cambia dónde se guardan los datos: plegado. */}
      <DangerZone
        title={t("admin.database.dangerTitle", {
          defaultValue: "Cambiar de motor o migrar",
        })}
        description={t("admin.database.dangerHint", {
          defaultValue: "Solo si sabes lo que haces: requiere reiniciar HubPlay.",
        })}
      >
        {hasBundled && (
          <OneClickPicker
            liveDriver={liveDriver}
            livePath={status.data?.path ?? ""}
            onSaved={onSaved}
          />
        )}

        {banner && (
          <div role="status" className="rounded-(--radius-sm) bg-accent/10 px-3 py-2 text-sm text-accent">
            {banner}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="ghost"
            onClick={() =>
              restart.mutate(undefined, { onSuccess: () => setBanner(t("admin.database.restarting")) })
            }
            disabled={restart.isPending}
          >
            <RefreshCcw className="size-4" />
            {t("admin.database.restartOnly")}
          </Button>
          <button
            type="button"
            onClick={() => setCustomOpenManual(!customOpen)}
            className="ml-auto inline-flex items-center gap-1 text-sm text-text-muted hover:text-text-primary"
            aria-expanded={customOpen}
          >
            {customOpen ? <ChevronUp className="size-4" /> : <ChevronDown className="size-4" />}
            {t("admin.database.customDSN")}
          </button>
        </div>
        <MutationError of={[restart]} />

        {customOpen && <CustomDSNForm form={form} onChange={setForm} onSaved={onSaved} />}

        {liveDriver === "sqlite" && (
          <MigrationCard
            hasBundled={hasBundled}
            dsn={form.driver === "postgres" ? form.dsn : ""}
            onDsnChange={(dsn) => setForm({ driver: "postgres", path: "", dsn })}
          />
        )}
      </DangerZone>
    </div>
  );
}
