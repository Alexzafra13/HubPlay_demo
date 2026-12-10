import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Filter } from "lucide-react";
import { useAuditLog, useAuditEventTypes } from "@/api/hooks";
import type { AuditLogEntry } from "@/api/types";
import { Button, EmptyState, Input, Pager, Spinner } from "@/components/common";
import { useListSize } from "@/hooks/useListSize";
import { EventIcon, RowDetail, ActorCell, TargetCell } from "./AuditLogCells";
import { eventLabel } from "./auditLogLabels";

// AuditLogPanel — owner-OR-can_view_audit panel para consultar el
// audit log unificado (PR5).
//
// Layout:
//   [filtros sticky]
//      type dropdown | actor input | from / to date | search | apply
//   [tabla]
//      icono · tipo · actor · target · timestamp · IP
//      click en fila → drawer con payload completo + user agent
//   [footer]
//      "X de N" + paginación (prev / next)
//
// Decisiones de UX:
//  - Filtros se aplican al pulsar "Aplicar" (no on-change), porque
//    cada cambio dispara un query — escribir en el search box no
//    debe martillear la DB.
//  - El payload se renderiza tal cual (string JSON) por defecto;
//    cada event_type sabido (auth.login.ok, permission.changed,
//    etc.) tiene un pretty renderer que muestra los campos en lugar
//    del blob raw.
//  - Iconos por categoría — el eye scan rápido del operador es lo
//    que vale, no el texto.
//
// Página completa, no chunk dentro del system status. Va como una
// sección expandible al final de /admin/system (junto con
// LogsPanel/BackupPanel/etc.).

export function AuditLogPanel() {
  const { t } = useTranslation();
  // 10 rows on phones, 25 on desktop (see useListSize).
  const PAGE_SIZE = useListSize("table");
  const [showMoreFilters, setShowMoreFilters] = useState(false);

  const [appliedFilters, setAppliedFilters] = useState<{
    type: string;
    actor: string;
    from: string;
    to: string;
    q: string;
    offset: number;
  }>({
    type: "",
    actor: "",
    from: "",
    to: "",
    q: "",
    offset: 0,
  });
  const [draftType, setDraftType] = useState("");
  const [draftActor, setDraftActor] = useState("");
  const [draftFrom, setDraftFrom] = useState("");
  const [draftTo, setDraftTo] = useState("");
  const [draftQ, setDraftQ] = useState("");

  const { data: types } = useAuditEventTypes();
  const { data, isLoading, error } = useAuditLog({
    type: appliedFilters.type || undefined,
    actor: appliedFilters.actor || undefined,
    from: appliedFilters.from
      ? new Date(appliedFilters.from).toISOString()
      : undefined,
    to: appliedFilters.to
      ? new Date(appliedFilters.to).toISOString()
      : undefined,
    q: appliedFilters.q || undefined,
    limit: PAGE_SIZE,
    offset: appliedFilters.offset,
  });

  const [openRow, setOpenRow] = useState<AuditLogEntry | null>(null);

  function applyFilters() {
    setAppliedFilters({
      type: draftType,
      actor: draftActor,
      from: draftFrom,
      to: draftTo,
      q: draftQ,
      offset: 0,
    });
  }

  function clearFilters() {
    setDraftType("");
    setDraftActor("");
    setDraftFrom("");
    setDraftTo("");
    setDraftQ("");
    setAppliedFilters({
      type: "",
      actor: "",
      from: "",
      to: "",
      q: "",
      offset: 0,
    });
  }

  const total = data?.total ?? 0;
  const offset = appliedFilters.offset;
  const activeExtraFilters = [
    appliedFilters.actor,
    appliedFilters.from,
    appliedFilters.to,
  ].filter(Boolean).length;
  const anyFilter =
    activeExtraFilters > 0 || !!appliedFilters.type || !!appliedFilters.q;

  return (
    <section aria-labelledby="audit-panel-title">
      <header className="mb-4">
        <h2
          id="audit-panel-title"
          className="text-base font-semibold text-text-primary"
        >
          {t("admin.audit.title", { defaultValue: "Registro de actividad" })}
        </h2>
        <p className="mt-0.5 text-sm text-text-muted">
          {t("admin.audit.hintShort", {
            defaultValue:
              "Inicios de sesión, cambios de permisos y otras acciones sensibles de los últimos 90 días.",
          })}
        </p>
      </header>

      {/* ── Filtros: lo habitual a mano, lo raro plegado ─────────── */}
      <form
        className="mb-4 flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          applyFilters();
        }}
      >
        <div className="flex flex-col gap-2 sm:flex-row">
          <Input
            value={draftQ}
            onChange={(e) => setDraftQ(e.target.value)}
            placeholder={t("admin.audit.searchPlaceholder", {
              defaultValue: "Buscar usuario, IP…",
            })}
            aria-label={t("admin.audit.filterSearch", {
              defaultValue: "Buscar en payload/IP/UA",
            })}
            className="text-sm sm:flex-1"
          />
          <select
            value={draftType}
            onChange={(e) => setDraftType(e.target.value)}
            aria-label={t("admin.audit.filterType", {
              defaultValue: "Tipo de evento",
            })}
            className="rounded-md border border-border bg-bg-card px-2 py-2 text-sm sm:w-56"
          >
            <option value="">
              {t("admin.audit.filterTypeAll", {
                defaultValue: "Todos los eventos",
              })}
            </option>
            <option value="auth.">
              {t("admin.audit.cat.auth", { defaultValue: "Sesiones" })}
            </option>
            <option value="permission.">
              {t("admin.audit.cat.permission", { defaultValue: "Permisos" })}
            </option>
            <option value="upload.">
              {t("admin.audit.cat.upload", { defaultValue: "Subidas" })}
            </option>
            <option value="system.">
              {t("admin.audit.cat.system", { defaultValue: "Sistema" })}
            </option>
            {(types ?? []).map((tp) => (
              <option key={tp} value={tp}>
                {eventLabel(tp, t)}
              </option>
            ))}
          </select>
        </div>

        {showMoreFilters && (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <label className="flex flex-col gap-1">
              <span className="text-xs text-text-muted">
                {t("admin.audit.filterActor", {
                  defaultValue: "Actor (user id)",
                })}
              </span>
              <Input
                value={draftActor}
                onChange={(e) => setDraftActor(e.target.value)}
                placeholder="u-alex"
                className="text-sm"
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-xs text-text-muted">
                {t("admin.audit.filterFrom", { defaultValue: "Desde" })}
              </span>
              <Input
                type="datetime-local"
                value={draftFrom}
                onChange={(e) => setDraftFrom(e.target.value)}
                className="text-sm"
              />
            </label>
            <label className="flex flex-col gap-1">
              <span className="text-xs text-text-muted">
                {t("admin.audit.filterTo", { defaultValue: "Hasta" })}
              </span>
              <Input
                type="datetime-local"
                value={draftTo}
                onChange={(e) => setDraftTo(e.target.value)}
                className="text-sm"
              />
            </label>
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" size="sm">
            <Filter size={14} aria-hidden />
            {t("admin.audit.apply", { defaultValue: "Aplicar" })}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-expanded={showMoreFilters}
            onClick={() => setShowMoreFilters((v) => !v)}
          >
            {showMoreFilters
              ? t("admin.audit.lessFilters", { defaultValue: "Menos filtros" })
              : activeExtraFilters > 0
                ? t("admin.audit.moreFiltersActive", {
                    defaultValue: "Más filtros ({{count}})",
                    count: activeExtraFilters,
                  })
                : t("admin.audit.moreFilters", { defaultValue: "Más filtros" })}
          </Button>
          {anyFilter && (
            <Button
              type="button"
              onClick={clearFilters}
              variant="ghost"
              size="sm"
            >
              {t("admin.audit.clear", { defaultValue: "Limpiar" })}
            </Button>
          )}
        </div>
      </form>

      {/* ── Resultados ─────────────────────────────────────────── */}
      {isLoading && <Spinner />}

      {error && (
        <EmptyState
          title={t("admin.audit.loadErrorTitle", {
            defaultValue: "No se pudo cargar el log",
          })}
          description={error.message}
        />
      )}

      {data && data.rows.length === 0 && (
        <EmptyState
          title={t("admin.audit.emptyTitle", {
            defaultValue: "Sin eventos",
          })}
          description={t("admin.audit.emptyDesc", {
            defaultValue:
              "No hay eventos que coincidan con los filtros. Prueba a ampliar la ventana temporal.",
          })}
        />
      )}

      {data && data.rows.length > 0 && (
        <div className="overflow-hidden rounded-(--radius-md) border border-border bg-bg-card">
          {/* Desktop: table. */}
          <table className="hidden w-full text-sm md:table">
            <thead>
              <tr className="border-b border-border text-left text-xs text-text-muted">
                <th className="w-9 px-3 py-2 font-medium"></th>
                <th className="px-3 py-2 font-medium">
                  {t("admin.audit.colEvent", { defaultValue: "Evento" })}
                </th>
                <th className="px-3 py-2 font-medium">
                  {t("admin.audit.colActor", { defaultValue: "Actor" })}
                </th>
                <th className="px-3 py-2 font-medium">
                  {t("admin.audit.colTarget", { defaultValue: "Sobre" })}
                </th>
                <th className="px-3 py-2 font-medium">
                  {t("admin.audit.colWhen", { defaultValue: "Cuándo" })}
                </th>
                <th className="px-3 py-2 font-medium">IP</th>
              </tr>
            </thead>
            <tbody>
              {data.rows.map((row) => (
                <tr
                  key={row.id}
                  onClick={() => setOpenRow(row)}
                  className="cursor-pointer border-b border-border/50 last:border-b-0 hover:bg-bg-hover"
                >
                  <td className="px-3 py-2.5 text-text-muted">
                    <EventIcon type={row.event_type} />
                  </td>
                  <td className="px-3 py-2.5" title={row.event_type}>
                    {eventLabel(row.event_type, t)}
                  </td>
                  <td className="px-3 py-2.5 text-xs">
                    <ActorCell row={row} />
                  </td>
                  <td className="px-3 py-2.5 text-xs">
                    <TargetCell row={row} />
                  </td>
                  <td className="px-3 py-2.5 text-xs text-text-muted">
                    {new Date(row.created_at).toLocaleString()}
                  </td>
                  <td className="px-3 py-2.5 font-mono text-xs text-text-muted">
                    {row.ip_address}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>

          {/* Phone: two-line rows, no sideways scroll. */}
          <ul className="divide-y divide-border md:hidden">
            {data.rows.map((row) => (
              <li key={row.id}>
                <button
                  type="button"
                  onClick={() => setOpenRow(row)}
                  className="flex w-full items-start gap-3 px-3 py-3 text-left hover:bg-bg-hover"
                >
                  <span className="mt-0.5 shrink-0">
                    <EventIcon type={row.event_type} />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="flex items-baseline justify-between gap-2">
                      <span className="truncate text-sm text-text-primary">
                        {eventLabel(row.event_type, t)}
                      </span>
                      <span className="shrink-0 text-xs text-text-muted">
                        {new Date(row.created_at).toLocaleString(undefined, {
                          dateStyle: "short",
                          timeStyle: "short",
                        })}
                      </span>
                    </span>
                    <span className="mt-0.5 block truncate text-xs text-text-muted">
                      {row.actor_username ||
                        t("admin.audit.anonymous", { defaultValue: "anónimo" })}
                      {row.ip_address ? ` · ${row.ip_address}` : ""}
                    </span>
                  </span>
                </button>
              </li>
            ))}
          </ul>

          <div className="border-t border-border px-3 py-2">
            <Pager
              offset={offset}
              pageSize={PAGE_SIZE}
              total={total}
              onPage={(o) =>
                setAppliedFilters((prev) => ({ ...prev, offset: o }))
              }
            />
          </div>
        </div>
      )}

      {/* Drawer del row */}
      {openRow && <RowDetail row={openRow} onClose={() => setOpenRow(null)} />}
    </section>
  );
}
