import { AuditLogPanel } from "@/components/admin/AuditLogPanel";
import { AuthKeysPanel } from "@/components/admin/AuthKeysPanel";
import { AdminPageHeader } from "../AdminPageHeader";

// Seguridad — who did what (audit) and the keys that sign sessions.
// Each panel carries its own heading, so the page just stacks them.
export default function SecuritySettings() {
  return (
    <div>
      <AdminPageHeader section="security" />
      <div className="flex flex-col gap-10">
        <AuditLogPanel />
        <AuthKeysPanel />
      </div>
    </div>
  );
}
