import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, ChevronDown, ChevronRight, Copy } from "lucide-react";
import type { TFunction } from "i18next";
import {
  type LogEntry,
  type Level,
  LEVEL_STYLE,
  moduleOf,
  formatAttr,
  formatAttrPretty,
} from "./logEntry";

export function ConnectionPill({
  connected,
  t,
}: {
  connected: boolean;
  t: TFunction;
}) {
  return (
    <span
      className={[
        "inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[10px] font-medium",
        connected ? "bg-success/15 text-success" : "bg-warning/15 text-warning",
      ].join(" ")}
      title={
        connected
          ? t("admin.logs.connected", { defaultValue: "Conectado" })
          : t("admin.logs.disconnected", {
              defaultValue: "Reconectando…",
            })
      }
    >
      <span
        className={[
          "size-1.5 rounded-full",
          connected ? "bg-success" : "bg-warning",
        ].join(" ")}
      />
      {connected
        ? t("admin.logs.live", { defaultValue: "En vivo" })
        : t("admin.logs.reconnecting", {
            defaultValue: "Reconectando",
          })}
    </span>
  );
}

// ─── Level toggle (compact pill-button) ─────────────────────────────

export function LevelToggle({
  level,
  active,
  onClick,
}: {
  level: Level;
  active: boolean;
  onClick: () => void;
}) {
  const cls = LEVEL_STYLE[level];
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={active}
      className={[
        "rounded px-2 py-0.5 text-[10px] font-bold uppercase transition-colors",
        active ? cls.active : cls.inactive,
      ].join(" ")}
    >
      {level}
    </button>
  );
}

// ─── LogRow ─────────────────────────────────────────────────────────

export function LogRow({
  entry,
  onModuleClick,
}: {
  entry: LogEntry;
  onModuleClick: (mod: string) => void;
}) {
  const { t } = useTranslation();
  const [expanded, setExpanded] = useState(false);
  const [copied, setCopied] = useState(false);

  const mod = moduleOf(entry);
  const attrsWithoutModule = useMemo(() => {
    if (!entry.attrs) return null;
    const copy: Record<string, unknown> = { ...entry.attrs };
    delete copy.module;
    return Object.keys(copy).length > 0 ? copy : null;
  }, [entry.attrs]);
  const hasDetail = !!attrsWithoutModule;

  const time = (() => {
    try {
      return new Date(entry.ts).toLocaleTimeString();
    } catch {
      return entry.ts;
    }
  })();

  const borderColour = (() => {
    switch (entry.level) {
      case "ERROR":
        return "var(--color-error)";
      case "WARN":
        return "var(--color-warning)";
      case "DEBUG":
        return "var(--color-border-subtle)";
      default:
        return "var(--color-accent)";
    }
  })();

  const levelTextCls = (() => {
    switch (entry.level) {
      case "ERROR":
        return "text-error";
      case "WARN":
        return "text-warning";
      case "DEBUG":
        return "text-text-muted/70";
      default:
        return "text-text-secondary";
    }
  })();

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation();
    try {
      const payload = JSON.stringify(entry, null, 2);
      navigator.clipboard.writeText(payload);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1200);
    } catch {
      // navigator.clipboard puede fallar en contextos no-secure;
      // silenciamos en lugar de petar el row.
    }
  };

  return (
    <li
      className="group relative"
      style={{ borderLeft: `2px solid ${borderColour}` }}
    >
      <button
        type="button"
        onClick={() => hasDetail && setExpanded((e) => !e)}
        className={[
          "w-full px-3 py-2 text-left font-mono text-[11px] leading-relaxed",
          "hover:bg-bg-elevated/40 transition-colors",
          hasDetail ? "cursor-pointer" : "cursor-default",
        ].join(" ")}
      >
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <span className="flex-none text-text-muted tabular-nums">{time}</span>
          <span
            className={[
              "flex-none text-[9px] font-bold uppercase tracking-wider tabular-nums",
              levelTextCls,
            ].join(" ")}
            style={{ width: "44px" }}
          >
            {entry.level}
          </span>
          {mod && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onModuleClick(mod);
              }}
              className="flex-none rounded bg-bg-elevated px-1.5 py-0.5 text-[9px] font-mono text-text-secondary hover:bg-accent/10 hover:text-accent transition-colors"
            >
              {mod}
            </button>
          )}
          {/* Phones: the message takes its own full-width line. */}
          <span className="order-last min-w-0 basis-full break-words text-text-primary sm:order-none sm:flex-1 sm:basis-auto">
            {entry.msg}
          </span>
          {/* Acciones por entrada — solo visibles en hover para no
              competir con el contenido principal. */}
          <span className="flex-none flex items-center gap-1 opacity-0 group-hover:opacity-100 transition-opacity">
            <span
              role="button"
              tabIndex={0}
              onClick={handleCopy}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.stopPropagation();
                  handleCopy(e as unknown as React.MouseEvent);
                }
              }}
              title={t("admin.logs.copy", {
                defaultValue: "Copiar JSON",
              })}
              className="rounded p-1 text-text-muted hover:bg-bg-hover hover:text-text-primary cursor-pointer"
            >
              {copied ? (
                <Check className="size-3 text-success" />
              ) : (
                <Copy className="size-3" />
              )}
            </span>
            {hasDetail &&
              (expanded ? (
                <ChevronDown className="size-3 text-text-muted" />
              ) : (
                <ChevronRight className="size-3 text-text-muted" />
              ))}
          </span>
        </div>
        {/* Preview de attrs cuando NO esta expandido — formato
            compacto k=v para no romper la lectura rapida del msg. */}
        {!expanded && attrsWithoutModule && (
          <div className="mt-0.5 truncate text-text-muted/80 sm:pl-[140px]">
            {Object.entries(attrsWithoutModule)
              .slice(0, 6)
              .map(([k, v]) => `${k}=${formatAttr(v)}`)
              .join(" · ")}
          </div>
        )}
      </button>
      {/* Detalle expandido: tabla key/value de TODOS los attrs en
          formato legible. Cubre el caso en el que el preview de arriba
          oculta info que el admin necesita ver (errores con stack
          traces, payloads largos). */}
      {expanded && attrsWithoutModule && (
        <div className="mx-3 mb-2 rounded-md border border-border-subtle bg-bg-elevated px-3 py-2">
          <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 font-mono text-[11px]">
            {Object.entries(attrsWithoutModule).map(([k, v]) => (
              <div key={k} className="contents">
                <dt className="text-text-muted">{k}</dt>
                <dd className="text-text-primary break-all whitespace-pre-wrap">
                  {formatAttrPretty(v)}
                </dd>
              </div>
            ))}
          </dl>
        </div>
      )}
    </li>
  );
}

// ─── Helpers ────────────────────────────────────────────────────────
