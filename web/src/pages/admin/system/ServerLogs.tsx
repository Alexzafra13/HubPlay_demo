import { LogsPanel } from "@/components/admin/LogsPanel";
import { AdminPageHeader } from "../AdminPageHeader";

// Registros — live server log stream.
export default function ServerLogs() {
  return (
    <div>
      <AdminPageHeader section="logs" />
      <LogsPanel />
    </div>
  );
}
