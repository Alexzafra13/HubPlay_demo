import { useEffect, useMemo, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import {
  useAdminStorageDisks,
  useDeleteLibrary,
  useAllLibraries,
  useScanProgress,
} from "@/api/hooks";
import { ScanProgressBanner } from "@/components/admin/ScanProgressBanner";
import { Button, EmptyState, Modal, Skeleton } from "@/components/common";
import type { ContentType, Library } from "@/api/types";
import type { LibraryDiskInfo } from "./librariesAdmin/LibraryCard";
import { LIBRARY_SECTIONS } from "./librariesAdmin/constants";
import { SectionChevron } from "./librariesAdmin/SectionChevron";
import {
  LibraryCard,
  type RefreshMessage,
} from "./librariesAdmin/LibraryCard";
import { LibraryEditModal } from "./librariesAdmin/LibraryEditModal";
import { TrashSection } from "./librariesAdmin/TrashSection";
import { useCan } from "@/hooks/useCan";
import { AdminPageHeader } from "./AdminPageHeader";
import { GlassPanel } from "@/components/common/GlassPanel";

export default function LibrariesAdmin() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { data: libraries, isLoading, error } = useAllLibraries();
  const deleteLibrary = useDeleteLibrary();
  const scans = useScanProgress();
  const canManage = useCan("can_manage_libraries");
  // Storage breakdown: per-library size (SUM(items.size) en SQL) +
  // mount point del disco fisico (gopsutil). Cadencia lenta (60s);
  // refetch automatico cuando el admin vuelve al panel tras un scan.
  // Si el endpoint falla, las cards caen a "—" en lugar de romper.
  const { data: storage } = useAdminStorageDisks();
  const diskByLibrary = useMemo(() => {
    const m = new Map<string, LibraryDiskInfo>();
    for (const disk of storage?.disks ?? []) {
      for (const lib of disk.libraries) {
        m.set(lib.id, {
          sizeBytes: lib.size_bytes,
          fileCount: lib.file_count,
          mount: disk.mount,
          mountTotalBytes: disk.total_bytes,
          mountUsedBytes: disk.used_bytes,
          mountUsedPercent: disk.used_percent,
        });
      }
    }
    return m;
  }, [storage]);

  // Page-level UI state. "New" lives at /admin/libraries/new now
  // (URL = state), so the page only owns row-scoped overlays:
  // which row is being edited (target → Sheet) or deleted (target →
  // confirm). The refresh banner is global because the user can
  // trigger several refreshes in a row.
  const [editTarget, setEditTarget] = useState<Library | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Library | null>(null);
  const [refreshMessage, setRefreshMessage] = useState<RefreshMessage | null>(null);
  const [collapsedSections, setCollapsedSections] = useState<Set<ContentType>>(
    () => new Set(),
  );

  function toggleSection(type: ContentType) {
    setCollapsedSections((prev) => {
      const next = new Set(prev);
      if (next.has(type)) next.delete(type);
      else next.add(type);
      return next;
    });
  }

  // Auto-clear refresh message after 4 seconds.
  useEffect(() => {
    if (!refreshMessage) return;
    const timer = setTimeout(() => setRefreshMessage(null), 4000);
    return () => clearTimeout(timer);
  }, [refreshMessage]);

  function handleDelete() {
    if (!deleteTarget) return;
    deleteLibrary.mutate(deleteTarget.id, {
      onSuccess: () => setDeleteTarget(null),
    });
  }

  if (isLoading) {
    return (
      <div className="flex flex-col gap-6">
        <div className="flex items-center justify-between">
          <Skeleton variant="text" width={140} height={20} />
          <Skeleton variant="rectangular" width={120} height={36} />
        </div>
        {LIBRARY_SECTIONS.slice(0, 2).map((section) => (
          <div key={section.type} className="flex flex-col gap-3">
            <Skeleton variant="text" width={180} height={18} />
            <ul className="flex flex-col gap-2">
              {Array.from({ length: 2 }, (_, i) => (
                <li key={`${section.type}-skeleton-${i}`}>
                  <GlassPanel>
                  <div className="flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-center sm:gap-4">
                    <div className="flex flex-1 flex-col gap-2">
                      <Skeleton variant="text" width="40%" />
                      <Skeleton variant="text" width="65%" />
                    </div>
                    <div className="flex gap-1">
                      <Skeleton variant="rectangular" width={64} height={28} />
                      <Skeleton variant="rectangular" width={64} height={28} />
                    </div>
                  </div>
                  </GlassPanel>
                </li>
              ))}
            </ul>
          </div>
        ))}
      </div>
    );
  }

  if (error) {
    return (
      <EmptyState
        title={t("admin.libraries.failedToLoad")}
        description={t("common.loadErrorHint")}
      />
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <AdminPageHeader
        flush
        section="libraries"
        actions={
          canManage && (
            <Button onClick={() => navigate("/admin/libraries/new")}>
              {t("admin.libraries.addLibrary")}
            </Button>
          )
        }
      />

      {refreshMessage && (
        <div
          role="status"
          className={[
            "rounded-(--radius-md) border px-3 py-2 text-[13px]",
            refreshMessage.type === "success"
              ? "border-success/30 bg-success/10 text-success"
              : "border-error/30 bg-error/10 text-error",
          ].join(" ")}
        >
          {refreshMessage.text}
        </div>
      )}

      <ScanProgressBanner scans={scans} />

      {libraries && libraries.length > 0 ? (
        <div className="flex flex-col gap-5">
          {LIBRARY_SECTIONS.map(({ type, labelKey, dotClass, textClass }) => {
            const libs = libraries.filter((l) => l.content_type === type);
            if (libs.length === 0) return null;
            const isOpen = !collapsedSections.has(type);
            return (
              <section key={type} className="flex flex-col">
                <button
                  type="button"
                  onClick={() => toggleSection(type)}
                  aria-expanded={isOpen}
                  className="flex items-center gap-2.5 px-1 py-2 text-left"
                >
                  <span className={textClass}>
                    <SectionChevron open={isOpen} />
                  </span>
                  <span
                    aria-hidden
                    className={["size-1.5 rounded-full", dotClass].join(" ")}
                  />
                  <span
                    className={[
                      "text-sm font-medium",
                      textClass,
                    ].join(" ")}
                  >
                    {t(labelKey)}
                  </span>
                  <span className="text-sm text-text-muted tabular-nums">
                    {libs.length}
                  </span>
                </button>
                {isOpen && (
                  <ul className="flex flex-col gap-2">
                    {libs.map((lib) => (
                      <LibraryCard
                        key={lib.id}
                        library={lib}
                        diskInfo={diskByLibrary.get(lib.id)}
                        scanning={scans.has(lib.id)}
                        onEdit={setEditTarget}
                        onDelete={setDeleteTarget}
                        onShowMessage={setRefreshMessage}
                      />
                    ))}
                  </ul>
                )}
              </section>
            );
          })}
        </div>
      ) : (
        <EmptyState
          title={t("admin.libraries.noLibraries")}
          description={t("admin.libraries.noLibrariesHint")}
          action={
            canManage && (
              <Button onClick={() => navigate("/admin/libraries/new")}>
                {t("admin.libraries.addLibrary")}
              </Button>
            )
          }
        />
      )}

      <TrashSection />

      {editTarget && (
        <LibraryEditModal
          target={editTarget}
          onClose={() => setEditTarget(null)}
        />
      )}

      <Modal
        isOpen={deleteTarget !== null}
        onClose={() => setDeleteTarget(null)}
        title={t("admin.libraries.deleteLibrary")}
        size="sm"
      >
        <div className="flex flex-col gap-4">
          <p className="text-sm text-text-secondary">
            <Trans
              i18nKey="admin.libraries.deleteConfirm"
              values={{ name: deleteTarget?.name ?? "" }}
              components={{ strong: <strong className="text-text-primary" /> }}
            />
          </p>

          {deleteLibrary.error && (
            <p className="text-xs text-error">{deleteLibrary.error.message}</p>
          )}

          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={() => setDeleteTarget(null)}>
              {t("common.cancel")}
            </Button>
            <Button
              variant="danger"
              isLoading={deleteLibrary.isPending}
              onClick={handleDelete}
            >
              {t("common.delete")}
            </Button>
          </div>
        </div>
      </Modal>

    </div>
  );
}
