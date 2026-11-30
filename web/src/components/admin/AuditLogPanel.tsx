import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  ClipboardList,
  LogIn,
  LogOut,
  ShieldCheck,
  UserPlus,
  UserMinus,
  KeyRound,
  Library as LibraryIcon,
  Tv,
  Edit3,
  Image as ImageIcon,
  Globe,
  Save,
  Upload as UploadIcon,
  AlertTriangle,
  Filter,
} from "lucide-react";

import { useAuditLog, useAuditEventTypes } from "@/api/hooks";
import type { AuditLogEntry } from "@/api/types";
import { Button, EmptyState, Input, Pager, Spinner } from "@/components/common";
import { useListSize } from "@/hooks/useListSize";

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
  const activeExtraFilters = [appliedFilters.actor, appliedFilters.from, appliedFilters.to].filter(Boolean).length;
  const anyFilter = activeExtraFilters > 0 || !!appliedFilters.type || !!appliedFilters.q;

  return (
    <section aria-labelledby="audit-panel-title">
      <header className="mb-4">
        <h2 id="audit-panel-title" className="text-base font-semibold text-text-primary">
          {t("admin.audit.title", { defaultValue: "Registro de actividad" })}
        </h2>
        <p className="mt-0.5 text-sm text-text-muted">
          {t("admin.audit.hintShort", {
            defaultValue: "Inicios de sesión, cambios de permisos y otras acciones sensibles de los últimos 90 días.",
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
            aria-label={t("admin.audit.filterSearch", { defaultValue: "Buscar en payload/IP/UA" })}
            className="text-sm sm:flex-1"
          />
          <select
            value={draftType}
            onChange={(e) => setDraftType(e.target.value)}
            aria-label={t("admin.audit.filterType", { defaultValue: "Tipo de evento" })}
            className="rounded-md border border-border bg-bg-card px-2 py-2 text-sm sm:w-56"
          >
            <option value="">
              {t("admin.audit.filterTypeAll", { defaultValue: "Todos los eventos" })}
            </option>
            <option value="auth.">{t("admin.audit.cat.auth", { defaultValue: "Sesiones" })}</option>
            <option value="permission.">{t("admin.audit.cat.permission", { defaultValue: "Permisos" })}</option>
            <option value="upload.">{t("admin.audit.cat.upload", { defaultValue: "Subidas" })}</option>
            <option value="system.">{t("admin.audit.cat.system", { defaultValue: "Sistema" })}</option>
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
                {t("admin.audit.filterActor", { defaultValue: "Actor (user id)" })}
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
            <Button type="button" onClick={clearFilters} variant="ghost" size="sm">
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
        <div className="overflow-hidden rounded-[--radius-md] border border-border bg-bg-card">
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
                      {row.actor_username || t("admin.audit.anonymous", { defaultValue: "anónimo" })}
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
              onPage={(o) => setAppliedFilters((prev) => ({ ...prev, offset: o }))}
            />
          </div>
        </div>
      )}

      {/* Drawer del row */}
      {openRow && (
        <RowDetail row={openRow} onClose={() => setOpenRow(null)} />
      )}
    </section>
  );
}

// eventLabel turns the wire event type into words. Unknown types
// fall back to the raw code so nothing is ever hidden.
const EVENT_LABELS: Record<string, string> = {
  "auth.login.ok": "Inicio de sesión",
  "auth.login.failed": "Inicio de sesión fallido",
  "auth.logout": "Cierre de sesión",
  "auth.refresh": "Sesión renovada",
  "user.created": "Usuario creado",
  "user.deleted": "Usuario eliminado",
  "user.updated": "Usuario modificado",
  "user.password.changed": "Contraseña cambiada",
  "user.password.reset": "Contraseña restablecida",
  "permission.changed": "Permisos cambiados",
  "library.created": "Biblioteca creada",
  "library.updated": "Biblioteca modificada",
  "library.deleted": "Biblioteca eliminada",
  "system.restart": "Reinicio del servidor",
  "system.backup": "Copia de seguridad",
  "system.restore": "Restauración de copia",
};

function eventLabel(
  type: string,
  t: (key: string, opts?: Record<string, unknown>) => string,
): string {
  const fallback = EVENT_LABELS[type];
  if (!fallback) return type;
  return t(`admin.audit.events.${type.replace(/\./g, "_")}`, { defaultValue: fallback });
}

// ─── EventIcon ──────────────────────────────────────────────────────

function EventIcon({ type }: { type: string }) {
  // Mapa prefix → componente. El eye scan rápido del operador
  // ("¿qué fue esto?") se beneficia mucho de iconos consistentes
  // por categoría.
  const cls = "text-text-muted";
  const sz = 14;
  if (type.startsWith("auth.login.ok"))
    return <LogIn size={sz} className="text-green-500" aria-hidden />;
  if (type.startsWith("auth.login.failed"))
    return <AlertTriangle size={sz} className="text-red-500" aria-hidden />;
  if (type.startsWith("auth.logout"))
    return <LogOut size={sz} className={cls} aria-hidden />;
  if (type.startsWith("permission."))
    return <ShieldCheck size={sz} className="text-amber-400" aria-hidden />;
  if (type === "user.created")
    return <UserPlus size={sz} className="text-green-500" aria-hidden />;
  if (type === "user.deleted")
    return <UserMinus size={sz} className="text-red-500" aria-hidden />;
  if (type.startsWith("user.password"))
    return <KeyRound size={sz} className="text-amber-400" aria-hidden />;
  if (type.startsWith("library."))
    return <LibraryIcon size={sz} className={cls} aria-hidden />;
  if (type.startsWith("iptv."))
    return <Tv size={sz} className={cls} aria-hidden />;
  if (type.startsWith("metadata."))
    return <Edit3 size={sz} className={cls} aria-hidden />;
  if (type.startsWith("artwork."))
    return <ImageIcon size={sz} className={cls} aria-hidden />;
  if (type.startsWith("cors."))
    return <Globe size={sz} className={cls} aria-hidden />;
  if (type.startsWith("upload."))
    return <UploadIcon size={sz} className={cls} aria-hidden />;
  if (type.startsWith("system."))
    return <Save size={sz} className="text-red-500" aria-hidden />;
  return <ClipboardList size={sz} className={cls} aria-hidden />;
}

// ─── Detail drawer ──────────────────────────────────────────────────

function RowDetail({
  row,
  onClose,
}: {
  row: AuditLogEntry;
  onClose: () => void;
}) {
  const { t } = useTranslation();

  // Intenta parsear el payload como JSON para pintarlo formateado.
  // Si falla (raw string viejo, payload empty), lo muestra tal cual.
  const pretty = useMemo(() => {
    if (!row.payload) return "";
    try {
      return JSON.stringify(JSON.parse(row.payload), null, 2);
    } catch {
      return row.payload;
    }
  }, [row.payload]);

  return (
    <div
      role="dialog"
      aria-modal="true"
      onClick={onClose}
      onKeyDown={(e) => {
        if (e.key === "Escape") onClose();
      }}
      className="fixed inset-0 z-50 bg-black/50 flex items-center justify-center p-4"
    >
      <div
        role="presentation"
        onClick={(e) => e.stopPropagation()}
        onKeyDown={(e) => e.stopPropagation()}
        className="w-full max-w-2xl max-h-[80vh] overflow-auto rounded-lg border border-border bg-bg-base p-5 shadow-xl"
      >
        <div className="mb-3 flex items-start justify-between gap-3">
          <h3 className="text-base font-semibold flex items-center gap-2">
            <EventIcon type={row.event_type} />
            <span className="font-mono">{row.event_type}</span>
          </h3>
          <button
            type="button"
            onClick={onClose}
            className="text-text-muted hover:text-text-primary"
            aria-label={t("common.close", { defaultValue: "Cerrar" })}
          >
            ✕
          </button>
        </div>

        <dl className="grid grid-cols-1 sm:grid-cols-2 gap-x-4 gap-y-2 text-sm mb-4">
          <DLine label={t("admin.audit.detailWhen", { defaultValue: "Cuándo" })}>
            {new Date(row.created_at).toLocaleString()}
          </DLine>
          <DLine label={t("admin.audit.detailActor", { defaultValue: "Actor" })}>
            {row.actor_user_id ? (
              <div>
                {row.actor_username && (
                  <div className="font-medium">{row.actor_username}</div>
                )}
                <div className="font-mono text-xs text-text-muted">
                  {row.actor_user_id}
                </div>
              </div>
            ) : (
              <span className="text-text-muted italic">anónimo</span>
            )}
          </DLine>
          <DLine label={t("admin.audit.detailTarget", { defaultValue: "Sobre" })}>
            {row.target_type || row.target_id ? (
              <div>
                <div className="text-text-muted text-xs uppercase tracking-wide">
                  {row.target_type}
                </div>
                {row.target_type === "user" && row.target_username && (
                  <div className="font-medium">{row.target_username}</div>
                )}
                {row.target_id && (
                  <div className="font-mono text-xs text-text-muted break-all">
                    {row.target_id}
                  </div>
                )}
              </div>
            ) : (
              <span className="text-text-muted italic">–</span>
            )}
          </DLine>
          <DLine label="IP">{row.ip_address || "–"}</DLine>
          <DLine label={t("admin.audit.detailUA", { defaultValue: "Navegador" })} wide>
            <span className="text-xs">{row.user_agent || "—"}</span>
          </DLine>
        </dl>

        {pretty && (
          <div>
            <h4 className="text-xs uppercase tracking-wide text-text-muted mb-1">
              {t("admin.audit.detailPayload", { defaultValue: "Detalles" })}
            </h4>
            <pre className="rounded border border-border bg-bg-elevated p-3 text-xs font-mono overflow-x-auto">
              {pretty}
            </pre>
          </div>
        )}
      </div>
    </div>
  );
}

function DLine({
  label,
  children,
  wide,
}: {
  label: string;
  children: React.ReactNode;
  wide?: boolean;
}) {
  return (
    <div className={wide ? "sm:col-span-2" : undefined}>
      <dt className="text-xs uppercase tracking-wide text-text-muted">{label}</dt>
      <dd className="mt-0.5">{children}</dd>
    </div>
  );
}

function truncate(s: string, max: number): string {
  if (s.length <= max) return s;
  return s.slice(0, max - 1) + "…";
}

// ActorCell / TargetCell — preferimos pintar el username (legible) con
// el UUID truncado debajo en gris. Si no hay username (user borrado o
// evento sin actor), caemos al UUID truncado solo. El UUID completo
// queda en title= para que el operador pueda copiarlo si hace falta.
function ActorCell({ row }: { row: AuditLogEntry }) {
  if (!row.actor_user_id) {
    return <span className="text-text-muted italic">anónimo</span>;
  }
  if (row.actor_username) {
    return (
      <div className="leading-tight">
        <div className="font-medium text-text-primary">{row.actor_username}</div>
        <div
          className="font-mono text-[10px] text-text-muted"
          title={row.actor_user_id}
        >
          {truncate(row.actor_user_id, 12)}
        </div>
      </div>
    );
  }
  return (
    <span className="font-mono" title={row.actor_user_id}>
      {truncate(row.actor_user_id, 16)}
    </span>
  );
}

function TargetCell({ row }: { row: AuditLogEntry }) {
  if (!row.target_type && !row.target_id) {
    return <span className="text-text-muted">–</span>;
  }
  const name =
    row.target_type === "user" && row.target_username
      ? row.target_username
      : null;
  return (
    <div className="leading-tight">
      <div className="flex items-center gap-1">
        <span className="text-text-muted text-[10px] uppercase tracking-wide">
          {row.target_type}
        </span>
        {name && (
          <span className="font-medium text-text-primary">{name}</span>
        )}
      </div>
      {row.target_id && (
        <div
          className="font-mono text-[10px] text-text-muted"
          title={row.target_id}
        >
          {truncate(row.target_id, 16)}
        </div>
      )}
    </div>
  );
}
