import { useState } from "react";
import { useTranslation } from "react-i18next";
import { FileVideo } from "lucide-react";
import { Button } from "@/components/common";

// CollisionDecision: qué hacer con un fichero concreto que ya existe
// en el destino. El modal pre-arranque colecta una decisión por
// fichero (o aplica una a todos con los botones globales).
type CollisionDecision = "overwrite" | "rename" | "skip";

// CollisionItem: pareja fichero local + nombre que choca + decisión
// actual. Lo mantenemos como estructura porque el modal puede mostrar
// múltiples colisiones a la vez con cada una en su estado.
export interface CollisionItem {
  file: File;
  libraryID: string;
  subpath: string;
  // existingName == file.name si el sanitizer no lo modificó. Lo
  // duplicamos en la struct para que el modal pinte el nombre tal
  // cual se compara contra el server.
  existingName: string;
  decision: CollisionDecision;
}

export function CollisionModal({
  items,
  canOverwrite,
  onCancel,
  onConfirm,
}: {
  items: CollisionItem[];
  /** Pisar un fichero pide can_manage_libraries. */
  canOverwrite: boolean;
  onCancel: () => void;
  onConfirm: (items: CollisionItem[]) => void;
}) {
  const { t } = useTranslation();
  // `items` se usa SÓLO como semilla inicial — el modal acumula las
  // decisiones del usuario en `state` hasta que pulse Confirmar.
  // Derivarlo en render reiniciaría las decisiones en cada re-render
  // del padre, perdiendo el trabajo del usuario.
  const [state, setState] = useState(items);

  function applyAll(d: CollisionDecision) {
    setState((prev) => prev.map((it) => ({ ...it, decision: d })));
  }

  function setDecision(idx: number, d: CollisionDecision) {
    setState((prev) => {
      const next = [...prev];
      next[idx] = { ...next[idx], decision: d };
      return next;
    });
  }

  const skipCount = state.filter((s) => s.decision === "skip").length;
  const overwriteCount = state.filter((s) => s.decision === "overwrite").length;

  return (
    <div
      role="dialog"
      aria-modal="true"
      onClick={onCancel}
      onKeyDown={(e) => {
        if (e.key === "Escape") onCancel();
      }}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
    >
      <div
        role="presentation"
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => e.stopPropagation()}
        className="w-full max-w-2xl max-h-[80vh] overflow-hidden rounded-lg border border-border bg-bg-base shadow-2xl flex flex-col"
      >
        <header className="border-b border-border px-5 py-4">
          <h3 className="text-base font-semibold text-text-primary">
            {t("uploads.collision.title", {
              count: state.length,
              defaultValue: "{{count}} fichero(s) ya existen en el destino",
            })}
          </h3>
          <p className="mt-1 text-sm text-text-muted">
            {t("uploads.collision.hint", {
              defaultValue:
                "Decide qué hacer con cada uno. Sobrescribir reemplaza el fichero; renombrar añade un sufijo; saltar cancela esa subida.",
            })}
          </p>
        </header>

        <div className="flex flex-wrap items-center gap-2 border-b border-border bg-bg-elevated px-5 py-2 text-xs">
          <span className="text-text-muted mr-2">
            {t("uploads.collision.applyAll", {
              defaultValue: "Aplicar a todos:",
            })}
          </span>
          {canOverwrite && (
            <button
              type="button"
              onClick={() => applyAll("overwrite")}
              className="rounded-md border border-red-700/50 bg-red-900/20 px-2 py-1 text-red-200 hover:bg-red-900/40"
            >
              {t("uploads.collision.overwrite", { defaultValue: "Sobrescribir" })}
            </button>
          )}
          <button
            type="button"
            onClick={() => applyAll("rename")}
            className="rounded-md border border-border bg-bg-base px-2 py-1 text-text-secondary hover:bg-bg-hover"
          >
            {t("uploads.collision.rename", { defaultValue: "Renombrar" })}
          </button>
          <button
            type="button"
            onClick={() => applyAll("skip")}
            className="rounded-md border border-border bg-bg-base px-2 py-1 text-text-muted hover:bg-bg-hover"
          >
            {t("uploads.collision.skip", { defaultValue: "Saltar" })}
          </button>
        </div>

        <ul className="flex-1 overflow-y-auto divide-y divide-border/40">
          {state.map((it, i) => (
            // libraryID + subpath + nombre = ruta destino única, no
            // hay dos colisiones distintas que apunten al mismo path.
            // El índice sigue haciendo falta para setDecision(i, …).
            <li
              key={`${it.libraryID}:${it.subpath}/${it.existingName}`}
              className="flex flex-col gap-2 px-5 py-3 sm:flex-row sm:items-center sm:gap-3"
            >
              <span className="flex flex-1 items-center gap-2 truncate text-sm">
                <FileVideo
                  size={14}
                  className="shrink-0 text-text-muted"
                  aria-hidden
                />
                <span className="truncate font-mono">{it.existingName}</span>
                {it.subpath && (
                  <span className="text-xs text-text-muted shrink-0">
                    /{it.subpath}
                  </span>
                )}
              </span>
              <div className="flex gap-1 shrink-0">
                {canOverwrite && (
                  <CollisionDecisionPill
                    active={it.decision === "overwrite"}
                    tone="danger"
                    label={t("uploads.collision.overwrite", {
                      defaultValue: "Sobrescribir",
                    })}
                    onClick={() => setDecision(i, "overwrite")}
                  />
                )}
                <CollisionDecisionPill
                  active={it.decision === "rename"}
                  tone="default"
                  label={t("uploads.collision.rename", {
                    defaultValue: "Renombrar",
                  })}
                  onClick={() => setDecision(i, "rename")}
                />
                <CollisionDecisionPill
                  active={it.decision === "skip"}
                  tone="muted"
                  label={t("uploads.collision.skip", {
                    defaultValue: "Saltar",
                  })}
                  onClick={() => setDecision(i, "skip")}
                />
              </div>
            </li>
          ))}
        </ul>

        <footer className="flex items-center justify-between gap-3 border-t border-border bg-bg-elevated px-5 py-3">
          <p className="text-xs text-text-muted">
            {t("uploads.collision.summary", {
              count: state.length,
              skip: skipCount,
              overwrite: overwriteCount,
              defaultValue:
                "{{count}} total · {{overwrite}} sobrescribir · {{skip}} saltar",
            })}
          </p>
          <div className="flex gap-2">
            <Button variant="secondary" onClick={onCancel}>
              {t("common.cancel", { defaultValue: "Cancelar" })}
            </Button>
            <Button onClick={() => onConfirm(state)}>
              {t("uploads.collision.confirm", { defaultValue: "Aplicar" })}
            </Button>
          </div>
        </footer>
      </div>
    </div>
  );
}

function CollisionDecisionPill({
  active,
  tone,
  label,
  onClick,
}: {
  active: boolean;
  tone: "default" | "danger" | "muted";
  label: string;
  onClick: () => void;
}) {
  const tones: Record<typeof tone, string> = {
    default: active
      ? "border-accent bg-accent/15 text-accent"
      : "border-border bg-bg-base text-text-secondary hover:bg-bg-hover",
    danger: active
      ? "border-red-500 bg-red-900/40 text-red-200"
      : "border-border bg-bg-base text-text-secondary hover:bg-red-900/20",
    muted: active
      ? "border-text-muted bg-bg-base text-text-primary"
      : "border-border bg-bg-base text-text-muted hover:bg-bg-hover",
  };
  return (
    <button
      type="button"
      onClick={onClick}
      className={[
        "rounded-md border px-2 py-1 text-xs font-medium transition-all",
        tones[tone],
      ].join(" ")}
    >
      {label}
    </button>
  );
}
