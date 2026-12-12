import { AddonsPanel } from "@/components/admin/AddonsPanel";
import { AdminPageHeader } from "./AdminPageHeader";

export default function SourcesAdmin() {
  return (
    <div className="flex flex-col gap-6">
      <AdminPageHeader section="sources" flush />
      <AddonsPanel />
    </div>
  );
}
