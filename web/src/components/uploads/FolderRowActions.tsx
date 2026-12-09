import { Check, Pencil, Trash2, X } from "lucide-react";

// ─── RowActions ──────────────────────────────────────────────────────
//
// Iconos secundarios (rename + delete) que aparecen al hacer hover en
// una fila. group-hover:opacity-100 los esconde por defecto para que
// la fila normal se vea limpia — el operador descubre que existen al
// pasar el ratón. Pequeños + accent on hover de cada uno; sin
// confirmaciones visuales aquí — la confirmación del delete vive en
// el handler con confirm(). Mismo lenguaje visual que el resto del
// proyecto (kebab menu admin).
export function RowActions({
  onRename,
  onDelete,
  renameLabel,
  deleteLabel,
}: {
  onRename: () => void;
  onDelete: () => void;
  renameLabel: string;
  deleteLabel: string;
}) {
  return (
    <div className="flex items-center gap-0.5 pr-2 opacity-0 group-hover/row:opacity-100 focus-within:opacity-100 transition-opacity">
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation();
          onRename();
        }}
        aria-label={renameLabel}
        title={renameLabel}
        className="rounded p-1 text-text-muted hover:bg-bg-base hover:text-accent transition-colors"
      >
        <Pencil size={12} aria-hidden />
      </button>
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation();
          onDelete();
        }}
        aria-label={deleteLabel}
        title={deleteLabel}
        className="rounded p-1 text-text-muted hover:bg-bg-base hover:text-red-400 transition-colors"
      >
        <Trash2 size={12} aria-hidden />
      </button>
    </div>
  );
}

// ─── RenameRow ───────────────────────────────────────────────────────
//
// Reemplaza la fila normal cuando se está renombrando. autoFocus +
// select all para que el operador pueda escribir el nombre nuevo
// directamente o usar Enter/Esc para confirmar/cancelar sin click.
export function RenameRow({
  icon,
  value,
  onChange,
  onConfirm,
  onCancel,
  isPending,
  inline,
}: {
  icon: React.ReactNode;
  value: string;
  onChange: (v: string) => void;
  onConfirm: () => void;
  onCancel: () => void;
  isPending: boolean;
  inline?: boolean;
}) {
  return (
    <div
      className={["flex items-center gap-2", inline ? "" : "px-3 py-1.5"].join(
        " ",
      )}
    >
      {icon}
      <input
        type="text"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            onConfirm();
          } else if (e.key === "Escape") {
            e.preventDefault();
            onCancel();
          }
        }}
        onFocus={(e) => {
          // Select all para que escribir reemplace el nombre actual
          // — es lo que el operador típicamente quiere.
          e.target.select();
        }}
        className="flex-1 rounded-sm border border-accent/60 bg-bg-base px-1.5 py-0.5 text-sm text-text-primary outline-none focus:border-accent"
      />
      <button
        type="button"
        onClick={onConfirm}
        disabled={isPending || !value.trim()}
        aria-label="confirm"
        className="rounded p-1 text-green-500 hover:bg-bg-base disabled:opacity-30"
      >
        <Check size={13} aria-hidden />
      </button>
      <button
        type="button"
        onClick={onCancel}
        aria-label="cancel"
        className="rounded p-1 text-text-muted hover:bg-bg-base"
      >
        <X size={13} aria-hidden />
      </button>
    </div>
  );
}
