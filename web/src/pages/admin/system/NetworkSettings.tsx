import { useTranslation } from "react-i18next";

import { AdminCard } from "@/components/admin/AdminCard";
import { CorsOriginsPanel } from "@/components/admin/CorsOriginsPanel";
import { useCan } from "@/hooks/useCan";
import { AdminPageHeader } from "../AdminPageHeader";
import { ConnectionFacts } from "./ServerFacts";
import { SystemSettingsSection } from "./SystemSettingsSection";

// Red y acceso — how the server is reached: the public URL (editable),
// the addresses it currently answers on (read-only) and, for advanced
// setups, which external web apps may call the API.
export default function NetworkSettings() {
  const { t } = useTranslation();
  const isOwner = useCan("is_owner");
  return (
    <div>
      <AdminPageHeader section="network" />
      <div className="flex flex-col gap-6">
        <SystemSettingsSection groups={["connection"]} />
        <AdminCard
          title={t("admin.network.addressesTitle", { defaultValue: "Direcciones" })}
          description={t("admin.network.addressesHint", {
            defaultValue: "Dónde responde HubPlay ahora mismo. Se cambian en el fichero de configuración.",
          })}
        >
          <ConnectionFacts />
        </AdminCard>
        {isOwner && <CorsOriginsPanel />}
      </div>
    </div>
  );
}
