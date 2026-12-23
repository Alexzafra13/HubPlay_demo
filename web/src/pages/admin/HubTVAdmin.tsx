import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Plus } from "lucide-react";
import { useDeleteHubTVChannel, useHubTVAdminChannels, useSaveHubTVChannel } from "@/api/hooks";
import type { HubTVChannel } from "@/api/types";
import { Button, EmptyState, MutationError, Spinner } from "@/components/common";
import { GlassSwitch } from "@/components/common/GlassToggle";
import { ChannelWizard } from "@/components/admin/hubtv/ChannelWizard";
import { isWholeLibrary, newChannel, nextNumber } from "@/components/admin/hubtv/presets";
import { HubTVLogo } from "@/components/hubtv/HubTVLogo";
import { hubtvNumber } from "@/components/hubtv/broadcast";
import { AdminPageHeader } from "./AdminPageHeader";

// Admin → HubPlay TV: los canales hechos con la biblioteca. Crearlos y
// cambiarlos es del admin; los ve cualquiera en TV en vivo.

/** Cuántas cosas eligió el admin; null = toda la biblioteca. */
function pickedCount(c: HubTVChannel): number | null {
  if (isWholeLibrary(c.content)) return null;
  return (
    (c.content.library_ids?.length ?? 0) +
    (c.content.genres?.length ?? 0) +
    (c.content.collection_ids?.length ?? 0) +
    (c.content.series_ids?.length ?? 0) +
    (c.content.item_ids?.length ?? 0)
  );
}

export default function HubTVAdmin() {
  const { t } = useTranslation();
  const { data, isLoading, error } = useHubTVAdminChannels();
  const save = useSaveHubTVChannel();
  const del = useDeleteHubTVChannel();
  const [editing, setEditing] = useState<HubTVChannel | null>(null);
  const channels = data ?? [];
  const create = () => setEditing(newChannel("cinema", nextNumber(channels)));

  return (
    <div className="flex flex-col gap-6">
      <AdminPageHeader
        section="hubtv"
        actions={
          channels.length > 0 && (
            <Button onClick={create}>
              <Plus className="size-4" />
              {t("admin.hubtv.new")}
            </Button>
          )
        }
      />
      <MutationError of={[save, del]} />
      {isLoading ? (
        <Spinner />
      ) : error && !data ? (
        <EmptyState title={t("admin.hubtv.loadError")} description={error.message} />
      ) : channels.length === 0 ? (
        <EmptyState
          icon={<HubTVLogo className="h-10" />}
          title={t("admin.hubtv.emptyTitle")}
          description={t("admin.hubtv.emptyDesc")}
          action={<Button onClick={create}>{t("admin.hubtv.new")}</Button>}
        />
      ) : (
        <ul className="flex flex-col gap-2">
          {channels.map((c) => (
            <li key={c.id} className="flex flex-col gap-2 rounded-2xl bg-white/[0.04] px-4 py-3 ring-1 ring-white/10 sm:flex-row sm:items-center sm:gap-4">
              {/* En el móvil, los botones bajan a su fila: si no, el nombre
                  se quedaba en "H…". */}
              <div className="flex min-w-0 flex-1 items-center gap-3">
                <span className="w-10 shrink-0 text-center text-lg font-semibold tabular-nums text-text-secondary">{hubtvNumber(c.number)}</span>
                <span aria-hidden className="size-3 shrink-0 rounded-full" style={{ backgroundColor: c.color }} />
                <div className="min-w-0 flex-1">
                  <p className="truncate font-semibold text-white">{c.name}</p>
                  <p className="truncate text-sm text-text-secondary">
                    {t(`admin.hubtv.templates.${c.template}.name`)} ·{" "}
                    {pickedCount(c) === null ? t("admin.hubtv.content.all") : t("admin.hubtv.content.picked", { count: pickedCount(c) })}
                  </p>
                </div>
                <GlassSwitch
                  checked={c.enabled}
                  onChange={(v) => save.mutate({ ...c, enabled: v })}
                  aria-label={t("admin.hubtv.enabled")}
                />
              </div>
              <div className="-mr-2 flex justify-end gap-1 sm:mr-0">
                <Button variant="ghost" size="sm" onClick={() => setEditing(c)}>
                  {t("common.edit")}
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    if (c.id && window.confirm(t("admin.hubtv.confirmDelete", { name: c.name }))) del.mutate(c.id);
                  }}
                >
                  {t("common.delete")}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}
      {editing && <ChannelWizard initial={editing} onClose={() => setEditing(null)} />}
    </div>
  );
}
