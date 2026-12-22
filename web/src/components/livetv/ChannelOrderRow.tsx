import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSortable } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  ArrowDownToLine,
  ArrowUpToLine,
  Eye,
  EyeOff,
  GripVertical,
} from "lucide-react";
import type { DraftChannel } from "./ChannelOrderEditor";
import { GlassCheckbox } from "@/components/common/GlassToggle";

interface SortableRowProps {
  channel: DraftChannel;
  realIndex: number;
  total: number;
  selected: boolean;
  onToggleSelect: () => void;
  onToggleHidden: () => void;
  onMoveToTop: () => void;
  onMoveToBottom: () => void;
  /** Undefined disables the logo edit affordance — the per-user
   *  surface passes nothing because users don't curate logos. */
  onEditLogo?: () => void;
  editingPos: boolean;
  onStartEditPos: () => void;
  onCancelEditPos: () => void;
  onCommitPos: (value: string) => void;
}

export function SortableRow({
  channel,
  realIndex,
  total,
  selected,
  onToggleSelect,
  onToggleHidden,
  onMoveToTop,
  onMoveToBottom,
  onEditLogo,
  editingPos,
  onStartEditPos,
  onCancelEditPos,
  onCommitPos,
}: SortableRowProps) {
  const { t } = useTranslation();
  const inputRef = useRef<HTMLInputElement | null>(null);
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: channel.id });

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
  };

  return (
    <li
      ref={setNodeRef}
      style={style}
      className={[
        "flex items-center gap-1.5 px-2 py-2 text-sm transition-colors sm:gap-2 sm:px-3",
        channel.hidden ? "opacity-50" : "",
        isDragging ? "z-10 bg-bg-elevated shadow-lg" : "",
        selected ? "bg-accent/5" : "",
      ].join(" ")}
      data-testid="customize-row"
    >
      <GlassCheckbox
        checked={selected}
        onChange={onToggleSelect}
        aria-label={t("livetv.customize.selectRow", {
          defaultValue: "Seleccionar {{name}}",
          name: channel.name,
        })}
      />

      <button
        type="button"
        {...attributes}
        {...listeners}
        aria-label={t("livetv.customize.dragHandle", {
          defaultValue: "Arrastrar para reordenar {{name}}",
          name: channel.name,
        })}
        className="cursor-grab touch-none rounded p-1 text-text-muted hover:bg-bg-elevated focus:outline-none focus:ring-1 focus:ring-accent active:cursor-grabbing"
      >
        <GripVertical className="size-4" />
      </button>

      {/* Position cell — click to edit. Input commits on Enter / blur,
          cancels on Escape. */}
      {editingPos ? (
        <input
          ref={(el) => {
            inputRef.current = el;
            if (el) {
              el.focus();
              el.select();
            }
          }}
          type="number"
          min={1}
          max={total}
          defaultValue={realIndex + 1}
          onBlur={(e) => onCommitPos(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              onCommitPos((e.target as HTMLInputElement).value);
            } else if (e.key === "Escape") {
              e.preventDefault();
              onCancelEditPos();
            }
          }}
          aria-label={t("livetv.customize.jumpTo", {
            defaultValue: "Mover a posición",
          })}
          className="w-10 rounded border border-accent bg-bg-base px-1 py-0.5 text-right font-mono text-xs text-text-primary focus:outline-none sm:w-12"
        />
      ) : (
        <button
          type="button"
          onClick={onStartEditPos}
          aria-label={t("livetv.customize.jumpToFor", {
            defaultValue: "Cambiar posición de {{name}} (actual {{pos}})",
            name: channel.name,
            pos: realIndex + 1,
          })}
          className="w-8 shrink-0 rounded px-1 py-0.5 text-right font-mono text-xs text-text-muted hover:bg-bg-elevated hover:text-text-primary sm:w-12"
        >
          {realIndex + 1}
        </button>
      )}

      {/* Logo thumbnail. Click → abre el modal de override (sólo en
          el panel admin; en customize per-user esta función se omite y
          el thumbnail se renderiza como decoración no interactiva). El
          fallback de iniciales sustituye al <img> cuando falla el load
          — mismo patrón que ChannelCard. */}
      {(channel.logo_url || channel.logo_initials) && (
        <ChannelRowLogo channel={channel} onEdit={onEditLogo} />
      )}

      <div className="flex flex-1 flex-col min-w-0">
        <span className="truncate text-text-primary">{channel.name}</span>
        {channel.group_name && (
          <span className="truncate text-xs text-text-muted">
            {channel.group_name}
          </span>
        )}
      </div>

      <div className="flex shrink-0 items-center gap-0.5">
        <button
          type="button"
          onClick={onMoveToTop}
          disabled={realIndex === 0}
          aria-label={t("livetv.customize.moveToTop", {
            defaultValue: "Mover al principio",
          })}
          className="hidden rounded p-1.5 text-text-muted hover:bg-bg-elevated disabled:opacity-30 sm:inline-flex"
        >
          <ArrowUpToLine className="size-4" />
        </button>
        <button
          type="button"
          onClick={onMoveToBottom}
          disabled={realIndex === total - 1}
          aria-label={t("livetv.customize.moveToBottom", {
            defaultValue: "Mover al final",
          })}
          className="hidden rounded p-1.5 text-text-muted hover:bg-bg-elevated disabled:opacity-30 sm:inline-flex"
        >
          <ArrowDownToLine className="size-4" />
        </button>
        <button
          type="button"
          onClick={onToggleHidden}
          aria-label={
            channel.hidden
              ? t("livetv.customize.show")
              : t("livetv.customize.hide")
          }
          aria-pressed={channel.hidden}
          className={[
            "rounded p-1.5 hover:bg-bg-elevated",
            channel.hidden ? "text-error" : "text-text-muted",
          ].join(" ")}
        >
          {channel.hidden ? (
            <EyeOff className="size-4" />
          ) : (
            <Eye className="size-4" />
          )}
        </button>
      </div>
    </li>
  );
}

// ChannelRowLogo — thumbnail circular del logo del canal con fallback
// a iniciales coloreadas (mismo patrón que ChannelCard). Click abre el
// modal de override cuando onEdit está cableado; sin onEdit es puramente
// decorativo (caso per-user customize).
function ChannelRowLogo({
  channel,
  onEdit,
}: {
  channel: DraftChannel;
  onEdit?: () => void;
}) {
  const { t } = useTranslation();
  const [broken, setBroken] = useState(false);
  const showImg = channel.logo_url && !broken;
  const fallbackStyle = {
    backgroundColor: channel.logo_bg || "#1f2937",
    color: channel.logo_fg || "#ffffff",
  };
  const inner = (
    <span
      className="flex size-8 shrink-0 items-center justify-center overflow-hidden rounded-full text-[11px] font-semibold sm:size-9"
      style={fallbackStyle}
      aria-hidden={onEdit ? "true" : undefined}
    >
      {showImg ? (
        <img
          src={channel.logo_url || undefined}
          alt=""
          className="size-full object-cover"
          onError={() => setBroken(true)}
          loading="lazy"
        />
      ) : (
        <span>{channel.logo_initials || "?"}</span>
      )}
    </span>
  );
  if (!onEdit) return inner;
  return (
    <button
      type="button"
      onClick={onEdit}
      aria-label={t("livetv.customize.editLogo", {
        defaultValue: "Cambiar logo de {{name}}",
        name: channel.name,
      })}
      className="rounded-full focus:outline-none focus:ring-2 focus:ring-accent"
    >
      {inner}
    </button>
  );
}
