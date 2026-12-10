import { useTranslation } from "react-i18next";
import {
  X,
  CheckCircle2,
  XCircle,
  Loader2,
  FileVideo,
} from "lucide-react";
import { type ActiveUpload } from "@/api/hooks";
import type { UploadAuditEntry } from "@/api/types";
import { EmptyState, ProgressBar } from "@/components/common";
import { formatBytes } from "@/utils/formatBytes";

export function ActiveUploadRow({
  upload,
  onCancel,
}: {
  upload: ActiveUpload;
  onCancel: () => void;
}) {
  const { t } = useTranslation();

  // Mensajes localizados según status.
  const statusLabel = (() => {
    switch (upload.status) {
      case "queued":
        return t("uploads.statusQueued");
      case "uploading":
        return t("uploads.statusUploading");
      case "validating":
        return t("uploads.statusValidating");
      case "probing":
        return t("uploads.statusProbing");
      case "moving":
        return t("uploads.statusMoving");
      case "indexing":
        return t("uploads.statusIndexing");
      case "done":
        return t("uploads.statusDone");
      case "error":
        return t("uploads.statusError");
    }
  })();

  return (
    <li className="flex flex-col gap-2 rounded-(--radius-md) border border-border bg-bg-elevated p-3">
      <div className="flex items-center justify-between gap-3">
        <span className="flex items-center gap-2 truncate text-sm">
          {upload.status === "done" ? (
            <CheckCircle2 size={14} className="text-green-500 shrink-0" aria-hidden />
          ) : upload.status === "error" ? (
            <XCircle size={14} className="text-red-500 shrink-0" aria-hidden />
          ) : upload.status === "uploading" || upload.status === "queued" ? (
            <FileVideo size={14} className="text-text-muted shrink-0" aria-hidden />
          ) : (
            <Loader2 size={14} className="text-accent shrink-0 animate-spin" aria-hidden />
          )}
          <span className="truncate">{upload.filename}</span>
        </span>
        {(upload.status === "uploading" || upload.status === "queued") && (
          <button
            type="button"
            onClick={onCancel}
            aria-label={t("common.cancel")}
            className="text-text-muted hover:text-text-primary"
          >
            <X size={14} aria-hidden />
          </button>
        )}
      </div>

      {upload.status === "uploading" && (
        <ProgressBar value={upload.progress * 100} />
      )}

      <div className="flex items-center justify-between text-xs text-text-muted">
        <span>{statusLabel}</span>
        <span>{formatBytes(upload.size)}</span>
      </div>

      {upload.status === "error" && upload.errorMessage && (
        <p className="text-xs text-red-400" role="alert">
          {upload.errorMessage}
        </p>
      )}
    </li>
  );
}

// ─── UploadHistoryList ───────────────────────────────────────────────

export function UploadHistoryList({ entries }: { entries: UploadAuditEntry[] }) {
  const { t } = useTranslation();

  if (entries.length === 0) {
    return (
      <EmptyState
        title={t("uploads.historyEmptyTitle")}
        description={t("uploads.historyEmptyDesc")}
      />
    );
  }

  return (
    <ul className="flex flex-col gap-2">
      {entries.map((e) => (
        <li
          key={e.id}
          className="flex flex-col gap-1 rounded-(--radius-md) border border-border bg-bg-elevated p-3 sm:flex-row sm:items-center sm:gap-4"
        >
          <span className="flex items-center gap-2 truncate text-sm">
            <OutcomeIcon outcome={e.outcome} />
            <span className="truncate">{e.original_name}</span>
          </span>
          <span className="text-xs text-text-muted">
            {formatBytes(e.bytes)}
          </span>
          <span className="text-xs text-text-muted">
            {new Date(e.started_at).toLocaleString()}
          </span>
          <span className="text-xs text-text-muted sm:ml-auto">
            {t(`uploads.outcome_${e.outcome}`)}
          </span>
          {e.error_message && (
            <span className="text-xs text-red-400 sm:basis-full">
              {e.error_message}
            </span>
          )}
        </li>
      ))}
    </ul>
  );
}

function OutcomeIcon({
  outcome,
}: {
  outcome: UploadAuditEntry["outcome"];
}) {
  if (outcome === "accepted") {
    return (
      <CheckCircle2
        size={14}
        className="text-green-500 shrink-0"
        aria-hidden
      />
    );
  }
  return <XCircle size={14} className="text-red-500 shrink-0" aria-hidden />;
}

// ─── CollisionModal ──────────────────────────────────────────────────
//
// Cuando el operador suelta ficheros que ya existen en el destino, este
// modal pide una decisión por fichero antes de continuar. Tres acciones
// por fila:
//   - Sobrescribir: el upload pisa el fichero existente.
//   - Renombrar: el backend añade sufijo "-1", "-2"... (comportamiento
//     por defecto pre-modal, mantenido como red de seguridad).
//   - Saltar: el upload no se inicia para ese fichero.
//
// Tres botones globales arriba: "Sobrescribir todos", "Renombrar
// todos", "Saltar todos" — para subidas masivas con muchas colisiones
// (re-importar una librería desde otro servidor) hacer click por
// fichero sería tedioso.
