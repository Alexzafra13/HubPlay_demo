import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Lock, Trash2, Plus } from "lucide-react";
import { AdminCard } from "./AdminCard";

import {
  useCorsOrigins,
  useAddCorsOrigin,
  useDeleteCorsOrigin,
} from "@/api/hooks";
import { Button, EmptyState, Input, Spinner } from "@/components/common";

// CorsOriginsPanel — owner-only management de orígenes CORS añadidos
// en runtime via el panel admin (PR4 feature).
//
// Layout:
//   - Sección "Statics (YAML)" con candado y read-only.
//   - Sección "Dynamics (DB)" con nombre, nota, autor, fecha + botón
//     eliminar por fila.
//   - Formulario "Añadir origen" abajo: input para el origen + input
//     para la nota opcional + botón añadir.
//
// El backend valida el formato (https/http, sin path, sin wildcards,
// etc.) y devuelve un mensaje de error legible que el panel
// muestra inline. No replicamos esa validación cliente — el error
// del backend es la fuente de verdad y evita drift entre los dos.

export function CorsOriginsPanel() {
  const { t } = useTranslation();
  const { data, isLoading, error } = useCorsOrigins();
  const add = useAddCorsOrigin();
  const del = useDeleteCorsOrigin();

  const [newOrigin, setNewOrigin] = useState("");
  const [newNote, setNewNote] = useState("");
  const [feedback, setFeedback] = useState<{
    type: "success" | "error";
    text: string;
  } | null>(null);

  function clearFeedback() {
    setFeedback(null);
  }

  async function handleAdd(e: React.FormEvent) {
    e.preventDefault();
    if (!newOrigin.trim()) return;
    clearFeedback();
    try {
      await add.mutateAsync({ origin: newOrigin.trim(), note: newNote.trim() });
      setNewOrigin("");
      setNewNote("");
      setFeedback({
        type: "success",
        text: t("admin.cors.addedFeedback", { defaultValue: "Origen añadido." }),
      });
    } catch (err) {
      // El backend ya envía un mensaje legible — mostramos el suyo,
      // no traducimos a uno genérico. Caer a un texto i18n sólo si
      // el error no trae mensaje.
      const msg = err instanceof Error && err.message
        ? err.message
        : t("admin.cors.addError", { defaultValue: "No se pudo añadir el origen." });
      setFeedback({ type: "error", text: msg });
    }
  }

  async function handleDelete(origin: string) {
    clearFeedback();
    if (!confirm(t("admin.cors.deleteConfirm", { origin, defaultValue: "¿Eliminar {{origin}}?" }))) {
      return;
    }
    try {
      await del.mutateAsync(origin);
      setFeedback({
        type: "success",
        text: t("admin.cors.removedFeedback", { defaultValue: "Origen eliminado." }),
      });
    } catch (err) {
      const msg = err instanceof Error && err.message
        ? err.message
        : t("admin.cors.deleteError", { defaultValue: "No se pudo eliminar el origen." });
      setFeedback({ type: "error", text: msg });
    }
  }

  const fixedLabel = t("admin.cors.fixedLabel", { defaultValue: "Configuración" });

  return (
    <AdminCard
      title={t("admin.cors.title", { defaultValue: "Orígenes permitidos (CORS)" })}
      description={t("admin.cors.hintShort", {
        defaultValue:
          "Webs o apps externas que pueden llamar a la API de HubPlay. Solo hace falta si usas una.",
      })}
      footerHint={t("admin.cors.addExample", {
        defaultValue:
          "Formato: scheme://host[:port]. Sólo http o https; sin path ni wildcards.",
      })}
    >
      {feedback && (
        <div
          role="alert"
          className={`mb-3 rounded-md border px-3 py-2 text-sm ${
            feedback.type === "success"
              ? "border-success/30 bg-success/10 text-success"
              : "border-error/30 bg-error/10 text-error"
          }`}
        >
          {feedback.text}
        </div>
      )}

      {isLoading && <Spinner />}

      {error && (
        <EmptyState
          title={t("admin.cors.loadErrorTitle", { defaultValue: "No se pudo cargar la lista" })}
          description={error.message}
        />
      )}

      {data && (
        <div className="flex flex-col gap-4">
          <ul className="divide-y divide-border rounded-(--radius-sm) border border-border">
            {data.statics.map((o) => (
              <li key={o} className="flex items-center justify-between gap-3 px-3 py-2">
                <span className="min-w-0 truncate font-mono text-[13px] text-text-secondary">{o}</span>
                <span
                  className="inline-flex shrink-0 items-center gap-1 text-xs text-text-muted"
                  title={t("admin.cors.staticsTitle", { defaultValue: "Desde YAML (inmutables)" })}
                >
                  <Lock size={12} aria-hidden />
                  {fixedLabel}
                </span>
              </li>
            ))}
            {data.dynamics.map((e) => (
              <li key={e.origin} className="flex items-center justify-between gap-3 px-3 py-2">
                <div className="min-w-0 flex-1">
                  <p className="truncate font-mono text-[13px] text-text-primary">{e.origin}</p>
                  {e.note && <p className="mt-0.5 truncate text-xs text-text-muted">{e.note}</p>}
                </div>
                <button
                  type="button"
                  onClick={() => handleDelete(e.origin)}
                  disabled={del.isPending}
                  aria-label={t("common.remove", { defaultValue: "Eliminar" })}
                  className="shrink-0 rounded p-1 text-text-muted transition-colors hover:bg-bg-hover hover:text-error"
                >
                  <Trash2 size={14} aria-hidden />
                </button>
              </li>
            ))}
          </ul>
          {data.dynamics.length === 0 && (
            <p className="text-xs text-text-muted">
              {t("admin.cors.dynamicsEmpty", {
                defaultValue: "Aún no has añadido ninguno.",
              })}
            </p>
          )}

          <form onSubmit={handleAdd} className="flex min-w-0 flex-col gap-2 sm:flex-row">
            <Input
              value={newOrigin}
              onChange={(e) => setNewOrigin(e.target.value)}
              placeholder="https://app.example.com"
              aria-label={t("admin.cors.originLabel", { defaultValue: "Origen" })}
              className="min-w-0 font-mono text-sm sm:flex-[2]"
              required
            />
            <Input
              value={newNote}
              onChange={(e) => setNewNote(e.target.value)}
              placeholder={t("admin.cors.notePlaceholder", {
                defaultValue: "Nota (opcional)",
              })}
              aria-label={t("admin.cors.noteLabel", { defaultValue: "Nota" })}
              className="min-w-0 text-sm sm:flex-1"
            />
            <Button type="submit" isLoading={add.isPending} disabled={!newOrigin.trim()}>
              <Plus size={14} aria-hidden />
              {t("admin.cors.addCta", { defaultValue: "Añadir" })}
            </Button>
          </form>
        </div>
      )}
    </AdminCard>
  );
}
