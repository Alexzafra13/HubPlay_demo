import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Check } from "lucide-react";
import { useCollections, useGenres, useItems, useLibraries } from "@/api/hooks";
import type { HubTVContent } from "@/api/types";
import { isWholeLibrary, toggle } from "./presets";

// Paso 2 del asistente: qué entra en el canal. Por defecto toda la
// biblioteca; si se elige algo, solo eso (se suma: entra lo que esté en
// cualquiera de las cosas elegidas). Un filtro (géneros, sagas, series,
// bibliotecas), un buscador y la lista con casillas.

type Kind = "genres" | "collection_ids" | "series_ids" | "library_ids";

function Pill({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={`shrink-0 rounded-full px-3 py-1.5 text-sm transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent ${
        on ? "bg-white text-black" : "text-text-secondary hover:text-white"
      }`}
    >
      {children}
    </button>
  );
}

export function ContentPicker({ content, onChange }: { content: HubTVContent; onChange: (c: HubTVContent) => void }) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<"all" | "pick">(isWholeLibrary(content) ? "all" : "pick");
  const [kind, setKind] = useState<Kind>("genres");
  const [q, setQ] = useState("");
  const { data: libraries } = useLibraries();
  const { data: genres } = useGenres();
  const { data: collections } = useCollections();
  const { data: series } = useItems({ type: "series", limit: 500, sort_by: "sort_title" });
  const media = (libraries ?? []).filter((l) => l.content_type === "movies" || l.content_type === "shows");

  const lists: Record<Kind, { value: string; label: string }[]> = {
    genres: (genres ?? []).map((g) => ({ value: g.name, label: g.name })),
    // "Iron Man - Colección" → "Iron Man": ya se sabe que es una saga.
    collection_ids: (collections?.collections ?? []).map((c) => ({ value: c.id, label: c.name.replace(/\s*-\s*Colecci[oó]n$/i, "") })),
    series_ids: (series?.items ?? []).map((s) => ({ value: s.id, label: s.year ? `${s.title} (${s.year})` : s.title })),
    library_ids: media.map((l) => ({ value: l.id, label: l.name })),
  };
  const kinds: Kind[] = ["genres", "collection_ids", "series_ids", ...(media.length > 1 ? (["library_ids"] as Kind[]) : [])];
  const selected = content[kind] ?? [];
  const needle = q.trim().toLowerCase();
  const rows = needle ? lists[kind].filter((r) => r.label.toLowerCase().includes(needle)) : lists[kind];

  return (
    <div className="flex flex-col gap-4">
      <div className="flex gap-1 rounded-full bg-white/[0.06] p-1 ring-1 ring-inset ring-white/10 w-fit">
        <Pill
          on={mode === "all"}
          onClick={() => {
            setMode("all");
            onChange({ exclude_ids: content.exclude_ids });
          }}
        >
          {t("admin.hubtv.content.all")}
        </Pill>
        <Pill on={mode === "pick"} onClick={() => setMode("pick")}>
          {t("admin.hubtv.content.pick")}
        </Pill>
      </div>

      {mode === "all" ? (
        <p className="text-sm text-text-secondary">{t("admin.hubtv.content.allHint")}</p>
      ) : (
        <>
          <div role="tablist" className="-mx-1 flex gap-1 overflow-x-auto px-1 [scrollbar-width:none]">
            {kinds.map((k) => {
              const n = content[k]?.length ?? 0;
              return (
                <Pill
                  key={k}
                  on={kind === k}
                  onClick={() => {
                    setKind(k);
                    setQ("");
                  }}
                >
                  {t(`admin.hubtv.content.${k}`)}
                  {n > 0 && <span className="ml-1 tabular-nums opacity-70">· {n}</span>}
                </Pill>
              );
            })}
          </div>
          <input
            type="search"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={t("admin.hubtv.content.search")}
            aria-label={t("admin.hubtv.content.search")}
            className="rounded-xl bg-white/[0.06] px-3 py-2 text-sm text-white ring-1 ring-inset ring-white/10 placeholder:text-text-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
          />
          {/* La lista hace scroll dentro: los botones del asistente siguen a la vista. */}
          <ul className="-mx-2 flex max-h-[42dvh] flex-col overflow-y-auto">
            {rows.map((r) => {
              const on = selected.includes(r.value);
              return (
                <li key={r.value}>
                  <button
                    type="button"
                    role="checkbox"
                    aria-checked={on}
                    onClick={() => onChange({ ...content, [kind]: toggle(content[kind], r.value) })}
                    className="flex w-full items-center gap-3 rounded-lg px-2 py-2.5 text-left text-sm transition-colors hover:bg-white/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                  >
                    <span
                      aria-hidden
                      className={`flex size-5 shrink-0 items-center justify-center rounded-md ${on ? "bg-accent text-white" : "ring-1 ring-inset ring-white/25"}`}
                    >
                      {on && <Check className="size-3.5" strokeWidth={3} />}
                    </span>
                    <span className={`min-w-0 truncate ${on ? "font-medium text-white" : "text-text-secondary"}`}>{r.label}</span>
                  </button>
                </li>
              );
            })}
            {rows.length === 0 && <li className="px-2 py-3 text-sm text-text-muted">{t("admin.hubtv.content.none")}</li>}
          </ul>
        </>
      )}
    </div>
  );
}
