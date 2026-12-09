import { useMemo } from "react";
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
} from "lucide-react";
import type { AuditLogEntry } from "@/api/types";

export function EventIcon({ type }: { type: string }) {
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

export function RowDetail({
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
          <DLine
            label={t("admin.audit.detailWhen", { defaultValue: "Cuándo" })}
          >
            {new Date(row.created_at).toLocaleString()}
          </DLine>
          <DLine
            label={t("admin.audit.detailActor", { defaultValue: "Actor" })}
          >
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
          <DLine
            label={t("admin.audit.detailTarget", { defaultValue: "Sobre" })}
          >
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
          <DLine
            label={t("admin.audit.detailUA", { defaultValue: "Navegador" })}
            wide
          >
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
      <dt className="text-xs uppercase tracking-wide text-text-muted">
        {label}
      </dt>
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
export function ActorCell({ row }: { row: AuditLogEntry }) {
  if (!row.actor_user_id) {
    return <span className="text-text-muted italic">anónimo</span>;
  }
  if (row.actor_username) {
    return (
      <div className="leading-tight">
        <div className="font-medium text-text-primary">
          {row.actor_username}
        </div>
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

export function TargetCell({ row }: { row: AuditLogEntry }) {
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
        {name && <span className="font-medium text-text-primary">{name}</span>}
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
