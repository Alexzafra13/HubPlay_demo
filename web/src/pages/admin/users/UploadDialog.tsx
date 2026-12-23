import { useState, type FormEvent } from "react";
import { useTranslation } from "react-i18next";
import type { User } from "@/api/types";
import { useSetUserUpload } from "@/api/hooks";
import { Button, Input, Modal } from "@/components/common";
import { formatBytes } from "@/utils/formatBytes";

const GB = 1024 ** 3;
const DEFAULT_GB = 100;

/** Permiso y espacio para subir películas y series. */
export function UploadDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const { t } = useTranslation();
  const save = useSetUserUpload();
  const [enabled, setEnabled] = useState(!!user.can_upload);
  const [quota, setQuota] = useState(
    String(user.upload_quota_bytes ? Math.round((user.upload_quota_bytes / GB) * 10) / 10 : DEFAULT_GB),
  );
  const gb = Number(quota);
  const valid = !enabled || gb > 0;

  function submit(e: FormEvent) {
    e.preventDefault();
    if (!valid) return;
    save.mutate(
      {
        userId: user.id,
        canUpload: enabled,
        // Al quitar el permiso se conserva el espacio que tenía.
        quotaBytes: enabled ? Math.round(gb * GB) : (user.upload_quota_bytes ?? 0),
      },
      { onSuccess: onClose },
    );
  }

  return (
    <Modal isOpen onClose={onClose} title={t("admin.users.uploadTitle")} size="sm">
      <form onSubmit={submit} className="flex flex-col gap-4">
        <label className="flex items-center gap-2 text-sm text-text-primary">
          <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
          {t("admin.users.uploadAllow", { name: user.display_name || user.username })}
        </label>
        {enabled && (
          <Input
            label={t("admin.users.uploadQuota")}
            type="number"
            min="0.1"
            step="any"
            value={quota}
            onChange={(e) => setQuota(e.target.value)}
            required
          />
        )}
        <p className="text-xs text-text-muted">
          {t("admin.users.uploadUsed", { used: formatBytes(user.upload_used_bytes) })}
        </p>
        {save.error && <p className="text-xs text-error">{save.error.message}</p>}
        <div className="flex justify-end gap-3">
          <Button variant="secondary" type="button" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button type="submit" disabled={!valid} isLoading={save.isPending}>
            {t("common.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
