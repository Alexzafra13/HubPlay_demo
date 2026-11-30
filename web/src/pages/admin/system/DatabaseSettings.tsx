import { BackupPanel } from "@/components/admin/BackupPanel";
import { DatabasePanel } from "@/components/admin/DatabasePanel";
import { AdminPageHeader } from "../AdminPageHeader";

// Base de datos — backups first (the everyday action), engine second.
export default function DatabaseSettings() {
  return (
    <div>
      <AdminPageHeader section="database" />
      <div className="flex flex-col gap-10">
        <BackupPanel />
        <DatabasePanel />
      </div>
    </div>
  );
}
