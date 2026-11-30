import { CorsOriginsPanel } from "@/components/admin/CorsOriginsPanel";
import { AdminPageHeader } from "../AdminPageHeader";
import { SystemSettingsSection } from "./SystemSettingsSection";

// Red y acceso — public URL + which external frontends may call the API.
export default function NetworkSettings() {
  return (
    <div>
      <AdminPageHeader section="network" />
      <div className="flex flex-col gap-10">
        <SystemSettingsSection groups={["connection"]} />
        <CorsOriginsPanel />
      </div>
    </div>
  );
}
