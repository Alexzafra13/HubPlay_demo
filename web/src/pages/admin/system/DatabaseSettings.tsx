import { useTranslation } from "react-i18next";
import { useAdminDatabase } from "@/api/hooks";
import { AdminCard } from "@/components/admin/AdminCard";
import { BackupPanel } from "@/components/admin/BackupPanel";
import { DatabasePanel } from "@/components/admin/database/DatabasePanel";
import { AdminPageHeader } from "../AdminPageHeader";

// Base de datos — backups first (the everyday action), engine second.
export default function DatabaseSettings() {
  const { t } = useTranslation();
  const { data } = useAdminDatabase();
  return (
    <div>
      <AdminPageHeader section="database" />
      <div className="flex flex-col gap-10">
        {data?.driver === "postgres" ? (
          // El servidor solo sabe copiar SQLite.
          <AdminCard title={t("admin.backup.title")} description={t("admin.backup.postgresHint")} />
        ) : (
          <BackupPanel />
        )}
        <DatabasePanel />
      </div>
    </div>
  );
}
