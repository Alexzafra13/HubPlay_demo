// LibraryCard — one row inside its section group on the LibrariesAdmin
// page.
//
// The card calls its own mutation hooks (scan / refresh-meta / refresh-
// images / refresh-M3U / refresh-EPG) so the page doesn't have to
// drill 12 props per card. Toast-style feedback for the longer-running
// refresh operations is bubbled up via `onShowMessage` because the
// banner that renders the message is a single shared element above the
// list, not per-row.
//
// Edit + delete don't fire here — they're owned by the page (the page
// hosts the modal state). The card just notifies via callbacks.

import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { Badge, Button, KebabMenu } from "@/components/common";
import {
  useScanLibrary,
  useRefreshLibraryImages,
  useRefreshM3U,
  useRefreshEPG,
  useSetLibraryDisabled,
} from "@/api/hooks";
import type { Library } from "@/api/types";
import { useCan } from "@/hooks/useCan";
import { importSummary, originLabel, originTitle } from "./helpers";
import { formatBytes } from "@/utils/formatBytes";
import type { TFunction } from "i18next";
import { GlassPanel } from "@/components/common/GlassPanel";

export interface RefreshMessage {
  type: "success" | "error";
  text: string;
  libId: string;
}

// LibraryDiskInfo — peso de la biblioteca + stats del mount donde
// vive. Llega desde GET /admin/system/storage/disks, agrupado por
// disco fisico. La parent page (LibrariesAdmin) construye un
// map<libId, LibraryDiskInfo> a partir del response. Es undefined
// cuando:
//   - el endpoint todavia esta cargando (1ª render)
//   - la library no tiene paths (livetv M3U remoto)
//   - el endpoint fallo (degrade gracefully)
export interface LibraryDiskInfo {
  sizeBytes: number;
  fileCount: number;
  mount: string;
  mountTotalBytes: number;
  mountUsedBytes: number;
  mountUsedPercent: number;
}

interface LibraryCardProps {
  library: Library;
  diskInfo?: LibraryDiskInfo;
  scanning: boolean;
  onEdit: (lib: Library) => void;
  onDelete: (lib: Library) => void;
  onShowMessage: (msg: RefreshMessage) => void;
}

export function LibraryCard({
  library: lib,
  diskInfo,
  scanning,
  onEdit,
  onDelete,
  onShowMessage,
}: LibraryCardProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const scanLibrary = useScanLibrary();
  const refreshImages = useRefreshLibraryImages();
  const refreshM3U = useRefreshM3U();
  const refreshEPG = useRefreshEPG();
  const setDisabled = useSetLibraryDisabled();

  const isLivetv = lib.content_type === "livetv";
  // Los mismos permisos que pide el servidor para cada acción.
  const canManage = useCan("can_manage_libraries");
  const canIPTV = useCan("can_manage_iptv");
  const canArtwork = useCan("can_change_artwork");

  const report = (type: RefreshMessage["type"], text: string) =>
    onShowMessage({ type, text, libId: lib.id });

  const doRefreshM3U = () =>
    refreshM3U.mutate(lib.id, {
      onSuccess: (data) =>
        report("success", importSummary(data, t)),
      onError: () => report("error", t("admin.libraries.refreshM3UFailed")),
    });

  const toggleDisabled = () =>
    setDisabled.mutate(
      { id: lib.id, disabled: !lib.disabled },
      {
        onSuccess: () =>
          report("success", t(lib.disabled ? "admin.libraries.enabledDone" : "admin.libraries.disabledDone", { name: lib.name })),
        onError: () => report("error", t("admin.libraries.toggleFailed")),
      },
    );

  const doRefreshEPG = () =>
    refreshEPG.mutate(lib.id, {
      onSuccess: (data) =>
        report("success", t("admin.libraries.refreshEPGSuccess", { count: data.programs_imported })),
      onError: () => report("error", t("admin.libraries.refreshEPGFailed")),
    });

  const doScan = (refreshMetadata = false) =>
    scanLibrary.mutate(
      { id: lib.id, refreshMetadata },
      {
        onSuccess: () => report("success", t("admin.libraries.scanStarted")),
        onError: () => report("error", t("admin.libraries.scanFailed")),
      },
    );

  const doRefreshImages = () =>
    refreshImages.mutate(
      { libraryId: lib.id },
      {
        onSuccess: (data) =>
          report("success", t("admin.libraries.refreshImagesSuccess", { count: data.updated })),
        onError: () => report("error", t("admin.libraries.refreshImagesFailed")),
      },
    );

  return (
    <li>
      <GlassPanel>
      <div className="flex flex-col gap-3 px-4 py-3 sm:flex-row sm:items-start sm:gap-4">
        <div className="min-w-0 flex-1">
          <h3 className="font-medium text-text-primary truncate">{lib.name}</h3>
          <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-text-muted min-w-0">
            <span className="shrink-0">
              <span className="tabular-nums text-text-secondary">{lib.item_count}</span>{" "}
              {isLivetv
                ? t("admin.libraries.channelsLower", { defaultValue: "canales" })
                : t("admin.libraries.itemsLower", { defaultValue: "elementos" })}
            </span>
            {originLabel(lib) && (
              <>
                <span aria-hidden className="size-0.5 rounded-full bg-border shrink-0" />
                <span className="font-mono truncate max-w-full" title={originTitle(lib)}>
                  {originLabel(lib)}
                </span>
              </>
            )}
            {lib.disabled && <Badge>{t("admin.libraries.disabled")}</Badge>}
            {scanning && (
              <>
                <span aria-hidden className="size-0.5 rounded-full bg-border shrink-0" />
                <Badge variant="warning">{t("admin.libraries.scanning")}</Badge>
              </>
            )}
          </div>
        </div>
        {/* One primary action, one secondary, the rest in "⋯". */}
        <div className="flex flex-wrap items-center gap-2 sm:shrink-0">
          {isLivetv && canIPTV && (
            <>
              {/* Channels, EPG, order and health live on the
                  library's own page: that's the primary action. */}
              <Button size="sm" onClick={() => navigate(`/admin/libraries/${lib.id}`)}>
                {t("admin.libraries.manage", { defaultValue: "Gestionar" })}
              </Button>
              {!lib.disabled && (
                <Button
                  variant="secondary"
                  size="sm"
                  isLoading={refreshM3U.isPending && refreshM3U.variables === lib.id}
                  onClick={doRefreshM3U}
                  title={originTitle(lib) || undefined}
                >
                  {t("admin.libraries.refreshM3U", { defaultValue: "Actualizar canales" })}
                </Button>
              )}
            </>
          )}
          {lib.disabled && canManage && (
            <Button variant="secondary" size="sm" isLoading={setDisabled.isPending} onClick={toggleDisabled}>
              {t("admin.libraries.enable")}
            </Button>
          )}
          {!isLivetv && canManage && (
            <Button
              variant="secondary"
              size="sm"
              isLoading={
                scanLibrary.isPending &&
                scanLibrary.variables?.id === lib.id &&
                !scanLibrary.variables?.refreshMetadata
              }
              disabled={scanning}
              onClick={() => doScan()}
            >
              {t("admin.libraries.scan")}
            </Button>
          )}
          <KebabMenu
            ariaLabel={t("admin.libraries.moreActions", {
              defaultValue: "Más acciones para {{name}}",
              name: lib.name,
            })}
            items={[
              {
                label: t("admin.libraries.refreshGuide", { defaultValue: "Actualizar guía" }),
                onClick: doRefreshEPG,
                hidden: !isLivetv || !canIPTV,
              },
              {
                label: t("admin.libraries.refreshMetadata"),
                hint: t("admin.libraries.refreshMetadataTooltip"),
                onClick: () => doScan(true),
                disabled: scanning,
                hidden: isLivetv || !canManage,
              },
              {
                label: t("admin.libraries.refreshImages"),
                onClick: doRefreshImages,
                disabled: scanning,
                hidden: isLivetv || !canArtwork,
              },
              {
                label: t("admin.libraries.disable"),
                hint: t("admin.libraries.disableHint"),
                onClick: toggleDisabled,
                disabled: setDisabled.isPending,
                hidden: !isLivetv || !!lib.disabled || !canManage,
              },
              { label: t("common.edit"), onClick: () => onEdit(lib), hidden: !canManage },
              { label: t("common.delete"), onClick: () => onDelete(lib), danger: true, hidden: !canManage },
            ]}
          />
        </div>
      </div>
      {/* Disk usage row — peso de la biblioteca (SQL SUM) + ocupacion
          del disco fisico donde vive (gopsutil statfs). Solo se
          renderiza cuando el endpoint /admin/system/storage/disks ha
          devuelto datos para esta library. Vive en su propia row
          al fondo del card con un fondo bg-bg-base muted para
          diferenciarse de la cabecera (no compite con el nombre +
          acciones de arriba). */}
      {diskInfo && <DiskUsageRow info={diskInfo} t={t} />}
      </GlassPanel>
    </li>
  );
}

function DiskUsageRow({
  info,
  t,
}: {
  info: LibraryDiskInfo;
  t: TFunction;
}) {
  const pct = info.mountUsedPercent;
  // Severity para la barra del mount (no de la biblioteca):
  // - verde < 75% del disco usado
  // - ambar 75-90
  // - rojo  >= 90 (¡toca borrar cosas!)
  const tone =
    pct < 75 ? "var(--color-success)"
      : pct < 90 ? "var(--color-warning)"
        : "var(--color-error)";
  return (
    <div className="rounded-b-(--radius-lg) border-t border-border-subtle bg-bg-base/40 px-4 py-2.5">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 text-[11px]">
        <span className="flex items-baseline gap-1.5">
          <span className="text-text-muted">
            {t("admin.libraries.diskWeight", { defaultValue: "Peso:" })}
          </span>
          <span className="font-medium text-text-secondary tabular-nums">
            {formatBytes(info.sizeBytes)}
          </span>
          {info.fileCount > 0 && (
            <span className="text-text-muted">
              {t("admin.libraries.fileCount", {
                defaultValue: "({{n}} ficheros)",
                n: info.fileCount.toLocaleString(),
              })}
            </span>
          )}
        </span>
        <span className="flex items-baseline gap-1.5 min-w-0">
          <span className="text-text-muted">
            {t("admin.libraries.diskMount", { defaultValue: "Disco:" })}
          </span>
          <span
            className="font-mono truncate max-w-[20ch] text-text-secondary"
            title={info.mount}
          >
            {info.mount}
          </span>
          <span className="text-text-muted">
            {t("admin.libraries.diskUsedOfTotal", {
              defaultValue: "{{used}} / {{total}} ({{pct}}%)",
              used: formatBytes(info.mountUsedBytes),
              total: formatBytes(info.mountTotalBytes),
              pct: pct.toFixed(0),
            })}
          </span>
        </span>
      </div>
      <div className="mt-1.5 h-0.5 w-full overflow-hidden rounded-full bg-bg-elevated">
        <div
          className="h-full transition-all"
          style={{ width: `${Math.min(100, pct)}%`, background: tone }}
        />
      </div>
    </div>
  );
}
