// ChannelOrderEditor — presentational list editor for channel
// reordering + per-channel visibility. Shared by the per-user
// personalisation page (/live-tv/customize) and the admin curation
// section (/admin/libraries/{id}).
//
// Affordances (v2 — replaces the one-position-at-a-time arrows):
//
//   - Drag & drop. Mouse, touch and keyboard via @dnd-kit. Focus
//     the grip handle, press Space to lift, arrows to move, Space
//     again to drop. Screen-reader announcements come for free.
//
//   - Position jump. Click the row number, type the destination,
//     press Enter. Lets the operator move a row from #340 to #5
//     without a 335-step drag.
//
//   - Search. Filter by name or group while the underlying order
//     is preserved. Drag still operates on the *real* indices, so
//     moves while filtered land correctly in the full list.
//
//   - Bulk selection. Checkboxes per row; sticky action bar shows
//     "hide", "show" and "move to…" once anything is selected.
//
//   - Sticky save bar with an unsaved-changes badge so the action
//     is never scrolled off-screen on a 500-row IPTV catalogue.
//
// Controlled component: the parent owns the draft array. The editor
// emits intent (reorder, toggle, bulk-hide) and the parent rebuilds
// the array — this keeps the save/reset mutations on the right side
// of the user-vs-admin scope boundary.

import { useCallback, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useListSize } from "@/hooks/useListSize";
import {
  DndContext,
  KeyboardSensor,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { Eye, EyeOff, RotateCcw, Save, Search, X } from "lucide-react";
import { Button, EmptyState, ShowMore, Spinner } from "@/components/common";
import { SortableRow } from "./ChannelOrderRow";
import { GlassCheckbox } from "@/components/common/GlassToggle";

export interface DraftChannel {
  id: string;
  name: string;
  group_name: string | null;
  hidden: boolean;
  // Optional logo metadata — only populated by the admin curation
  // surface, not the per-user customize flow (users don't edit logos).
  // When set, the row renders the actual logo thumbnail + a small
  // "edit logo" affordance; when undefined the row uses only initials.
  logo_url?: string;
  logo_initials?: string;
  logo_bg?: string;
  logo_fg?: string;
}

interface Props {
  draft: DraftChannel[];
  loading?: boolean;
  /** Move the item at `from` to index `to`. The parent applies the
   *  reorder (typically via `arrayMove`) — keeps the editor pure. */
  onReorder: (from: number, to: number) => void;
  onToggleHidden: (index: number) => void;
  /** Set hidden = `hidden` on the supplied channel ids in one go.
   *  Used by the bulk-action bar; the editor never mutates the draft
   *  directly. */
  onBulkSetHidden: (ids: string[], hidden: boolean) => void;
  /** Optional: open the per-channel logo override editor. Wired only
   *  by the admin curation surface. When undefined, the row hides the
   *  "edit logo" affordance entirely (per-user customize flow). */
  onEditLogo?: (channelID: string) => void;
  onSave: () => void;
  onReset: () => void;
  dirty: boolean;
  savePending: boolean;
  resetPending: boolean;
  savedMessage: string | null;
  /** Optional one-line description rendered above the list. Used by
   *  callers to clarify scope ("only your view" vs "the default
   *  every user sees"). */
  hint?: string;
  saveLabelKey?: string;
  resetLabelKey?: string;
  emptyTitleKey?: string;
  emptyHintKey?: string;
}

export function ChannelOrderEditor({
  draft,
  loading,
  onReorder,
  onToggleHidden,
  onBulkSetHidden,
  onEditLogo,
  onSave,
  onReset,
  dirty,
  savePending,
  resetPending,
  savedMessage,
  hint,
  saveLabelKey = "livetv.customize.save",
  resetLabelKey = "livetv.customize.reset",
  emptyTitleKey = "livetv.customize.empty",
  emptyHintKey = "livetv.customize.emptyHint",
}: Props) {
  const { t } = useTranslation();
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [editingPos, setEditingPos] = useState<string | null>(null);
  // Rows render in batches (25 on phones, 60 on desktop) so a 300+
  // channel playlist doesn't become one endless page. Moving a channel
  // anywhere still works through its position number.
  const step = useListSize("rows");
  const [extraRows, setExtraRows] = useState(0);

  // Pointer needs a small drag distance before activation; otherwise
  // a normal click on the row body would steal the focus from the
  // checkbox / position input.
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 5 } }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  );

  // Filtered VIEW. The underlying order is unchanged; we just gate
  // which rows render. Drag drops carry the *real* index in the
  // payload so a move while filtered still lands in the right slot
  // of the full list.
  const trimmed = query.trim().toLowerCase();
  const visible = useMemo(() => {
    if (!trimmed) return draft.map((c, i) => ({ channel: c, realIndex: i }));
    // Una pasada: filtra y empaqueta el realIndex a la vez. Antes hacía
    // map + filter (dos recorridos) sobre listas que pueden tener
    // cientos de canales.
    return draft.reduce<
      { channel: (typeof draft)[number]; realIndex: number }[]
    >((acc, channel, realIndex) => {
      const matches =
        channel.name.toLowerCase().includes(trimmed) ||
        (channel.group_name?.toLowerCase().includes(trimmed) ?? false);
      if (matches) acc.push({ channel, realIndex });
      return acc;
    }, []);
  }, [draft, trimmed]);

  const handleDragEnd = useCallback(
    (event: DragEndEvent) => {
      const { active, over } = event;
      if (!over || active.id === over.id) return;
      const from = draft.findIndex((c) => c.id === active.id);
      const to = draft.findIndex((c) => c.id === over.id);
      if (from === -1 || to === -1) return;
      onReorder(from, to);
    },
    [draft, onReorder],
  );

  const toggleSelect = useCallback((id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }, []);

  const clearSelection = useCallback(() => setSelected(new Set()), []);

  const rendered = useMemo(
    () => visible.slice(0, step + extraRows),
    [visible, step, extraRows],
  );

  const selectAllVisible = useCallback(() => {
    setSelected(new Set(rendered.map((v) => v.channel.id)));
  }, [rendered]);

  const handleBulkHide = useCallback(
    (hidden: boolean) => {
      onBulkSetHidden(Array.from(selected), hidden);
      clearSelection();
    },
    [onBulkSetHidden, selected, clearSelection],
  );

  const handleJumpTo = useCallback(
    (realIndex: number, rawValue: string) => {
      setEditingPos(null);
      const parsed = parseInt(rawValue, 10);
      if (Number.isNaN(parsed)) return;
      // 1-based input from the user; clamp to valid range.
      const target = Math.min(Math.max(parsed, 1), draft.length) - 1;
      if (target === realIndex) return;
      onReorder(realIndex, target);
    },
    [draft.length, onReorder],
  );

  if (loading) {
    return (
      <div className="flex justify-center py-12">
        <Spinner size="md" />
      </div>
    );
  }

  if (draft.length === 0) {
    return (
      <EmptyState title={t(emptyTitleKey)} description={t(emptyHintKey)} />
    );
  }

  const visibleIds = rendered.map((v) => v.channel.id);
  const allVisibleSelected =
    rendered.length > 0 && rendered.every((v) => selected.has(v.channel.id));
  const someSelected = selected.size > 0;
  const hiddenCount = draft.filter((c) => c.hidden).length;

  return (
    <div>
      {hint && <p className="mb-3 text-xs text-text-muted">{hint}</p>}

      {/* Toolbar: search + counters. */}
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <div className="relative flex-1 min-w-[180px]">
          <Search
            className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-text-muted"
            aria-hidden="true"
          />
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("livetv.customize.searchPlaceholder", {
              defaultValue: "Buscar canal o grupo…",
            })}
            aria-label={t("livetv.customize.searchPlaceholder", {
              defaultValue: "Buscar canal o grupo",
            })}
            className="w-full rounded-(--radius-md) border border-border bg-bg-card py-2 pl-8 pr-8 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none focus:ring-1 focus:ring-accent/30"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery("")}
              aria-label={t("livetv.customize.searchClear", {
                defaultValue: "Limpiar búsqueda",
              })}
              className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-text-muted hover:bg-bg-elevated"
            >
              <X className="size-3.5" />
            </button>
          )}
        </div>
        <span className="text-xs text-text-muted">
          {t("livetv.customize.counts", {
            defaultValue: "{{visible}} de {{total}} · {{hidden}} ocultos",
            visible: visible.length,
            total: draft.length,
            hidden: hiddenCount,
          })}
        </span>
      </div>

      {/* Bulk-selection action bar. Renders only when at least one
          row is selected so it doesn't compete with the empty state
          on first load. */}
      {someSelected && (
        <div
          role="region"
          aria-label={t("livetv.customize.bulkAriaLabel", {
            defaultValue: "Acciones en bloque",
          })}
          className="mb-2 flex flex-wrap items-center justify-between gap-2 rounded-(--radius-md) border border-accent/30 bg-accent/10 px-3 py-2 text-sm"
        >
          <span className="font-medium text-text-primary">
            {t("livetv.customize.bulkSelected", {
              defaultValue: "{{count}} seleccionados",
              count: selected.size,
            })}
          </span>
          <div className="flex flex-wrap items-center gap-1">
            <Button
              variant="ghost"
              size="sm"
              onClick={() => handleBulkHide(true)}
            >
              <EyeOff className="size-3.5" />
              {t("livetv.customize.bulkHide", { defaultValue: "Ocultar" })}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => handleBulkHide(false)}
            >
              <Eye className="size-3.5" />
              {t("livetv.customize.bulkShow", { defaultValue: "Mostrar" })}
            </Button>
            <Button variant="ghost" size="sm" onClick={clearSelection}>
              {t("livetv.customize.bulkClear", {
                defaultValue: "Quitar selección",
              })}
            </Button>
          </div>
        </div>
      )}

      {/* Sticky list header — checkbox to select all visible + column
          labels. The "#" column doubles as the position-jump trigger. */}
      <div className="mb-1 flex items-center gap-2 px-3 py-1.5 text-[11px] uppercase tracking-wide text-text-muted">
        <GlassCheckbox
          checked={allVisibleSelected}
          onChange={() =>
            allVisibleSelected ? clearSelection() : selectAllVisible()
          }
          aria-label={t("livetv.customize.selectAll", {
            defaultValue: "Seleccionar todo lo visible",
          })}
        />
        <span className="w-4" aria-hidden="true" />
        <span className="w-8 text-right sm:w-12">#</span>
        <span className="flex-1">
          {t("livetv.customize.colChannel", { defaultValue: "Canal" })}
        </span>
        <span className="text-right">
          {t("livetv.customize.colActions", { defaultValue: "Acciones" })}
        </span>
      </div>

      <DndContext
        sensors={sensors}
        collisionDetection={closestCenter}
        onDragEnd={handleDragEnd}
      >
        <SortableContext
          items={visibleIds}
          strategy={verticalListSortingStrategy}
        >
          <ol className="rounded-(--radius-md) border border-border bg-bg-card divide-y divide-border-subtle">
            {visible.length === 0 ? (
              <li className="px-3 py-6 text-center text-sm text-text-muted">
                {t("livetv.customize.noMatches", {
                  defaultValue: "Ningún canal coincide con la búsqueda.",
                })}
              </li>
            ) : (
              rendered.map(({ channel, realIndex }) => (
                <SortableRow
                  key={channel.id}
                  channel={channel}
                  realIndex={realIndex}
                  total={draft.length}
                  selected={selected.has(channel.id)}
                  onToggleSelect={() => toggleSelect(channel.id)}
                  onToggleHidden={() => onToggleHidden(realIndex)}
                  onMoveToTop={() => onReorder(realIndex, 0)}
                  onMoveToBottom={() => onReorder(realIndex, draft.length - 1)}
                  onEditLogo={
                    onEditLogo ? () => onEditLogo(channel.id) : undefined
                  }
                  editingPos={editingPos === channel.id}
                  onStartEditPos={() => setEditingPos(channel.id)}
                  onCancelEditPos={() => setEditingPos(null)}
                  onCommitPos={(value) => handleJumpTo(realIndex, value)}
                />
              ))
            )}
          </ol>
        </SortableContext>
      </DndContext>

      {visible.length > step && (
        <ShowMore
          shown={rendered.length}
          total={visible.length}
          step={step}
          onMore={() => setExtraRows((n) => n + step)}
        />
      )}

      {savedMessage && (
        <div
          role="status"
          className="mt-3 rounded-(--radius-sm) bg-success/10 px-3 py-2 text-sm text-success"
        >
          ✓ {savedMessage}
        </div>
      )}

      {/* Sticky save bar — visible only while there are unsaved
          changes, so the panel stays calm at rest. En el móvil, por
          encima de la barra de pestañas, que la tapaba. */}
      <div
        className={[
          "sticky bottom-[calc(env(safe-area-inset-bottom)+80px)] z-10 -mx-3 md:bottom-0 mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-border bg-bg-card/95 p-3 backdrop-blur transition-opacity",
          dirty ? "opacity-100" : "pointer-events-none opacity-0",
        ].join(" ")}
      >
        <span className="text-xs text-text-muted" aria-live="polite">
          {dirty
            ? t("livetv.customize.unsaved", {
                defaultValue: "Cambios sin guardar",
              })
            : ""}
        </span>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="ghost" onClick={onReset} disabled={resetPending}>
            <RotateCcw className="size-4" />
            {t(resetLabelKey)}
          </Button>
          <Button
            variant="primary"
            onClick={onSave}
            disabled={!dirty || savePending}
          >
            {savePending ? <Spinner size="sm" /> : <Save className="size-4" />}
            {t(saveLabelKey)}
          </Button>
        </div>
      </div>
    </div>
  );
}
