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

function Group({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <h4 className="text-xs font-semibold uppercase tracking-wider text-text-muted">{title}</h4>
      <div className="flex flex-wrap gap-2">{children}</div>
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
    <div className="flex flex-col gap-5">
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
            <Group title={t("admin.hubtv.content.libraries")}>
              {media.map((l) => (
                <Chip key={l.id} on={!!content.library_ids?.includes(l.id)} onClick={() => onChange({ ...content, library_ids: toggle(content.library_ids, l.id) })}>
                  {l.name}
                </Chip>
              ))}
            </Group>
          )}
          {genres && genres.length > 0 && (
            <Group title={t("admin.hubtv.content.genres")}>
              {genres.map((g) => (
                <Chip key={g.name} on={!!content.genres?.includes(g.name)} onClick={() => onChange({ ...content, genres: toggle(content.genres, g.name) })}>
                  {g.name}
                </Chip>
              ))}
            </Group>
          )}
          {collections && collections.collections.length > 0 && (
            <Group title={t("admin.hubtv.content.collections")}>
              {collections.collections.map((c) => (
                <Chip key={c.id} on={!!content.collection_ids?.includes(c.id)} onClick={() => onChange({ ...content, collection_ids: toggle(content.collection_ids, c.id) })}>
                  {c.name}
                </Chip>
              ))}
            </Group>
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
