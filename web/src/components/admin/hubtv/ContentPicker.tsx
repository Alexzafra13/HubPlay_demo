import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useCollections, useGenres, useLibraries, useSearch } from "@/api/hooks";
import type { HubTVContent, MediaItem } from "@/api/types";
import { isWholeLibrary, toggle } from "./presets";

// Paso 2 del asistente: qué entra en el canal. Por defecto toda la
// biblioteca; si se elige algo, solo eso (se suma: una película entra si
// está en alguna de las cosas elegidas).

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={`rounded-full px-3 py-1.5 text-sm transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent ${
        on ? "bg-accent text-white" : "bg-white/[0.06] text-text-secondary ring-1 ring-inset ring-white/10 hover:bg-white/10 hover:text-white"
      }`}
    >
      {children}
    </button>
  );
}

// Una lista larga (las sagas pueden ser cientos) enseña pocas: primero
// las elegidas, luego las primeras; con buscador y "Ver todas".
const SHOWN = 10;

function ChipGroup({
  title,
  items,
  selected,
  onToggle,
  searchLabel,
}: {
  title: string;
  items: { value: string; label: string }[];
  selected: string[];
  onToggle: (value: string) => void;
  searchLabel: string;
}) {
  const { t } = useTranslation();
  const [q, setQ] = useState("");
  const [all, setAll] = useState(false);
  const needle = q.trim().toLowerCase();
  const matching = needle ? items.filter((i) => i.label.toLowerCase().includes(needle)) : items;
  const ordered = [...matching.filter((i) => selected.includes(i.value)), ...matching.filter((i) => !selected.includes(i.value))];
  const visible = all || needle ? ordered : ordered.slice(0, Math.max(SHOWN, selected.length));
  const hidden = ordered.length - visible.length;
  return (
    <section className="flex flex-col gap-2">
      <h4 className="text-xs font-semibold uppercase tracking-wider text-text-muted">{title}</h4>
      {items.length > SHOWN && (
        <input
          type="search"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder={searchLabel}
          aria-label={searchLabel}
          className="rounded-xl bg-white/[0.06] px-3 py-2 text-sm text-white ring-1 ring-inset ring-white/10 placeholder:text-text-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        />
      )}
      <div className="flex flex-wrap gap-2">
        {visible.map((i) => (
          <Chip key={i.value} on={selected.includes(i.value)} onClick={() => onToggle(i.value)}>
            {i.label}
          </Chip>
        ))}
        {hidden > 0 && (
          <button type="button" onClick={() => setAll(true)} className="rounded-full px-3 py-1.5 text-sm font-medium text-accent hover:underline">
            {t("admin.hubtv.content.showAll", { count: hidden })}
          </button>
        )}
      </div>
    </section>
  );
}

export function ContentPicker({ content, onChange }: { content: HubTVContent; onChange: (c: HubTVContent) => void }) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<"all" | "pick">(isWholeLibrary(content) ? "all" : "pick");
  const [q, setQ] = useState("");
  // Nombres de las series elegidas (la búsqueda se va, la elección queda).
  const [seriesNames, setSeriesNames] = useState<Record<string, string>>({});
  const { data: libraries } = useLibraries();
  const { data: genres } = useGenres();
  const { data: collections } = useCollections();
  const { data: found } = useSearch(q.trim());
  const series = (found ?? []).filter((i: MediaItem) => i.type === "series").slice(0, 8);
  const media = (libraries ?? []).filter((l) => l.content_type === "movies" || l.content_type === "shows");

  return (
    // Con mucho que elegir, el paso hace scroll dentro y los botones del
    // asistente siguen a la vista (en el móvil se salía de la pantalla).
    <div className="-mx-1 flex max-h-[55dvh] flex-col gap-5 overflow-y-auto px-1">
      <div className="flex gap-2">
        <Chip
          on={mode === "all"}
          onClick={() => {
            setMode("all");
            onChange({ exclude_ids: content.exclude_ids });
          }}
        >
          {t("admin.hubtv.content.all")}
        </Chip>
        <Chip on={mode === "pick"} onClick={() => setMode("pick")}>
          {t("admin.hubtv.content.pick")}
        </Chip>
      </div>
      {mode === "all" ? (
        <p className="text-sm text-text-secondary">{t("admin.hubtv.content.allHint")}</p>
      ) : (
        <>
          <p className="text-sm text-text-secondary">{t("admin.hubtv.content.pickHint")}</p>
          {media.length > 1 && (
            <ChipGroup
              title={t("admin.hubtv.content.libraries")}
              items={media.map((l) => ({ value: l.id, label: l.name }))}
              selected={content.library_ids ?? []}
              onToggle={(v) => onChange({ ...content, library_ids: toggle(content.library_ids, v) })}
              searchLabel={t("admin.hubtv.content.search")}
            />
          )}
          {genres && genres.length > 0 && (
            <ChipGroup
              title={t("admin.hubtv.content.genres")}
              items={genres.map((g) => ({ value: g.name, label: g.name }))}
              selected={content.genres ?? []}
              onToggle={(v) => onChange({ ...content, genres: toggle(content.genres, v) })}
              searchLabel={t("admin.hubtv.content.searchGenres")}
            />
          )}
          {collections && collections.collections.length > 0 && (
            <ChipGroup
              title={t("admin.hubtv.content.collections")}
              items={collections.collections.map((c) => ({ value: c.id, label: c.name.replace(/\s*-\s*Colecci[oó]n$/i, "") }))}
              selected={content.collection_ids ?? []}
              onToggle={(v) => onChange({ ...content, collection_ids: toggle(content.collection_ids, v) })}
              searchLabel={t("admin.hubtv.content.searchCollections")}
            />
          )}
          <section className="flex flex-col gap-2">
            <h4 className="text-xs font-semibold uppercase tracking-wider text-text-muted">{t("admin.hubtv.content.series")}</h4>
            <input
              type="search"
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder={t("admin.hubtv.content.searchSeries")}
              aria-label={t("admin.hubtv.content.searchSeries")}
              className="rounded-xl bg-white/[0.06] px-3 py-2 text-sm text-white ring-1 ring-inset ring-white/10 placeholder:text-text-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            />
            <div className="flex flex-wrap gap-2">
              {(content.series_ids ?? []).map((id) => (
                <Chip key={id} on onClick={() => onChange({ ...content, series_ids: toggle(content.series_ids, id) })}>
                  {seriesNames[id] ?? t("admin.hubtv.content.seriesPicked")} ×
                </Chip>
              ))}
              {series
                .filter((s) => !content.series_ids?.includes(s.id))
                .map((s) => (
                  <Chip
                    key={s.id}
                    on={false}
                    onClick={() => {
                      setSeriesNames((m) => ({ ...m, [s.id]: s.title }));
                      onChange({ ...content, series_ids: toggle(content.series_ids, s.id) });
                    }}
                  >
                    + {s.title}
                    {s.year ? ` (${s.year})` : ""}
                  </Chip>
                ))}
            </div>
          </section>
        </>
      )}
    </div>
  );
}
