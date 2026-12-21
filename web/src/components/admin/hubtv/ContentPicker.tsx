import { useState } from "react";
import { useQueries } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Check, X } from "lucide-react";
import { api } from "@/api/client";
import { queryKeys, useCollections, useGenres, useItems, useSearch } from "@/api/hooks";
import type { HubTVContent } from "@/api/types";
import { isWholeLibrary, toggle } from "./presets";

// Paso 2 del asistente: qué entra en el canal. Por defecto toda la
// biblioteca. Si se elige: un buscador que mira a la vez géneros, sagas
// y series; sin escribir, unas pocas sugerencias (lo que más juego da a
// un canal). Lo elegido va arriba. Géneros y sagas son listas pequeñas
// que ya tiene la web; las series se buscan en el servidor al escribir.

type Kind = "genres" | "collection_ids" | "series_ids";
interface Row {
  kind: Kind;
  value: string;
  label: string;
  detail: string;
  /** Cuántas películas: para sugerir lo que más juego da. */
  weight?: number;
}

const SUGGESTED = 6;
const RESULTS = 8;

const topByWeight = (rows: Row[]) => [...rows].sort((a, b) => (b.weight ?? 0) - (a.weight ?? 0)).slice(0, SUGGESTED);

const sagaName = (name: string) => name.replace(/\s*-\s*Colecci[oó]n$/i, "");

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

function RowButton({ row, on, onToggle }: { row: Row; on: boolean; onToggle: () => void }) {
  return (
    <li>
      <button
        type="button"
        role="checkbox"
        aria-checked={on}
        aria-label={row.label}
        onClick={onToggle}
        className="flex w-full items-center gap-3 rounded-lg px-2 py-2 text-left transition-colors hover:bg-white/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
      >
        <span aria-hidden className={`flex size-5 shrink-0 items-center justify-center rounded-md ${on ? "bg-accent text-white" : "ring-1 ring-inset ring-white/25"}`}>
          {on && <Check className="size-3.5" strokeWidth={3} />}
        </span>
        <span className="min-w-0 flex-1">
          <span className={`block truncate text-sm ${on ? "font-medium text-white" : "text-white/90"}`}>{row.label}</span>
          <span className="block truncate text-xs text-text-muted">{row.detail}</span>
        </span>
      </button>
    </li>
  );
}

export function ContentPicker({ content, onChange }: { content: HubTVContent; onChange: (c: HubTVContent) => void }) {
  const { t } = useTranslation();
  const [mode, setMode] = useState<"all" | "pick">(isWholeLibrary(content) ? "all" : "pick");
  const [q, setQ] = useState("");
  const needle = q.trim().toLowerCase();
  const { data: genres } = useGenres();
  const { data: collections } = useCollections();
  // Sin escribir: las series añadidas hace poco; escribiendo, el servidor.
  const { data: recent } = useItems({ type: "series", sort_by: "added_at", sort_order: "desc", limit: SUGGESTED });
  const { data: found } = useSearch(needle.length >= 2 ? needle : "");

  const genreRows: Row[] = (genres ?? []).map((g) => ({ kind: "genres", value: g.name, label: g.name, detail: t("admin.hubtv.content.genreDetail", { count: g.count }), weight: g.count }));
  const sagaRows: Row[] = (collections?.collections ?? []).map((c) => ({
    kind: "collection_ids",
    value: c.id,
    label: sagaName(c.name),
    detail: t("admin.hubtv.content.sagaDetail", { count: c.item_count }),
    weight: c.item_count,
  }));
  const seriesRow = (s: { id: string; title: string; year?: number | null }): Row => ({
    kind: "series_ids",
    value: s.id,
    label: s.title,
    detail: s.year ? `${t("admin.hubtv.content.seriesDetail")} · ${s.year}` : t("admin.hubtv.content.seriesDetail"),
  });

  // Nombres de las series elegidas que no están a la vista (al editar).
  const known = new Map<string, string>();
  for (const s of [...(recent?.items ?? []), ...(found ?? [])]) known.set(s.id, s.title);
  const missing = (content.series_ids ?? []).filter((id) => !known.has(id));
  const fetched = useQueries({
    queries: missing.map((id) => ({ queryKey: queryKeys.item(id), queryFn: () => api.getItem(id), staleTime: 5 * 60_000 })),
  });
  fetched.forEach((r) => r.data && known.set(r.data.id, r.data.title));

  const rows: Row[] = needle
    ? [
        ...genreRows.filter((r) => r.label.toLowerCase().includes(needle)).slice(0, RESULTS),
        ...sagaRows.filter((r) => r.label.toLowerCase().includes(needle)).slice(0, RESULTS),
        ...(found ?? []).filter((i) => i.type === "series").slice(0, RESULTS).map(seriesRow),
      ]
    : [
        // Lo que más juego da: géneros y sagas con más películas.
        ...topByWeight(genreRows),
        ...topByWeight(sagaRows),
        ...(recent?.items ?? []).map(seriesRow),
      ];

  const picked: Row[] = [
    ...(content.genres ?? []).map((g) => ({ kind: "genres" as Kind, value: g, label: g, detail: "" })),
    ...(content.collection_ids ?? []).map((id) => ({ kind: "collection_ids" as Kind, value: id, label: sagaRows.find((r) => r.value === id)?.label ?? id, detail: "" })),
    ...(content.series_ids ?? []).map((id) => ({ kind: "series_ids" as Kind, value: id, label: known.get(id) ?? "…", detail: "" })),
  ];
  const isOn = (r: Row) => (content[r.kind] ?? []).includes(r.value);
  const flip = (r: Row) => onChange({ ...content, [r.kind]: toggle(content[r.kind], r.value) });

  return (
    <div className="flex flex-col gap-4">
      <div className="flex w-fit gap-1 rounded-full bg-white/[0.06] p-1 ring-1 ring-inset ring-white/10">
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
          {picked.length > 0 && (
            <div className="flex flex-wrap gap-1.5" aria-label={t("admin.hubtv.content.picked", { count: picked.length })}>
              {picked.map((r) => (
                <button
                  key={`${r.kind}:${r.value}`}
                  type="button"
                  onClick={() => flip(r)}
                  aria-label={t("admin.hubtv.content.remove", { name: r.label })}
                  className="inline-flex items-center gap-1 rounded-full bg-accent/20 py-1 pl-3 pr-2 text-sm text-white hover:bg-accent/30"
                >
                  {r.label}
                  <X className="size-3.5 opacity-70" />
                </button>
              ))}
            </div>
          )}
          <input
            type="search"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={t("admin.hubtv.content.search")}
            aria-label={t("admin.hubtv.content.search")}
            className="rounded-xl bg-white/[0.06] px-3 py-2.5 text-sm text-white ring-1 ring-inset ring-white/10 placeholder:text-text-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
          />
          {!needle && <p className="text-xs font-semibold uppercase tracking-wider text-text-muted">{t("admin.hubtv.content.suggested")}</p>}
          {/* La lista hace scroll dentro: los botones del asistente siguen a la vista. */}
          <ul className="-mx-2 flex max-h-[40dvh] flex-col overflow-y-auto">
            {rows.map((r) => (
              <RowButton key={`${r.kind}:${r.value}`} row={r} on={isOn(r)} onToggle={() => flip(r)} />
            ))}
            {rows.length === 0 && <li className="px-2 py-3 text-sm text-text-muted">{t("admin.hubtv.content.none")}</li>}
          </ul>
        </>
      )}
    </div>
  );
}
