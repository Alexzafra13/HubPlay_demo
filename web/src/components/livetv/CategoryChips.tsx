import { useTranslation } from "react-i18next";
import { GlassLens } from "@/components/liquid-glass/glass-lens";
import type { ChannelCategory } from "@/api/types";
import { CATEGORY_FILTER_ORDER } from "./categoryOrder";

/**
 * "all" is a virtual filter that keeps every channel. "no-signal" is
 * also virtual — it cuts across categories and surfaces channels that
 * the health pipeline has flagged as degraded (1–2 consecutive
 * failures). Truly-dead channels (≥3) are hidden by the server, so
 * "no-signal" is mostly a "channels currently failing on someone's
 * device but not yet retired" filter.
 */
export type CategoryFilter = ChannelCategory | "all" | "no-signal";

interface CategoryChipsProps {
  /** Category → count, as computed from the loaded channel list. */
  counts: Record<CategoryFilter, number>;
  active: CategoryFilter;
  onChange: (next: CategoryFilter) => void;
  /**
   * Display order. Categories with a zero count are hidden so the bar
   * stays tight on libraries that only carry a subset of categories.
   */
  order?: CategoryFilter[];
}

/**
 * categoryAccent maps each canonical category to a fixed swatch color.
 * These are UI-only — the canonical category name is what drives data.
 * Colors are chosen so neighbors don't clash and so the palette reads
 * well on the dark TV theme background.
 */
const categoryAccent: Record<CategoryFilter, string> = {
  all: "var(--tv-accent)",
  "no-signal": "#9ca3af",
  general: "#7aa2ff",
  news: "#ff6b78",
  sports: "#6be2a8",
  movies: "#ffb84a",
  music: "#c99bff",
  entertainment: "#8ee3c8",
  kids: "#ffd84a",
  culture: "#d8a36a",
  documentaries: "#7ed6ff",
  international: "#9cb4ff",
  travel: "#e36aa3",
  religion: "#b19cd9",
  adult: "#e74c3c",
};

export function CategoryChips({
  counts,
  active,
  onChange,
  order = CATEGORY_FILTER_ORDER,
}: CategoryChipsProps) {
  const { t } = useTranslation();

  // Pista de cristal con lente (GlassLens de Liquid Glass): al cambiar de
  // categoría la selección viaja como una lupa. La pista hace scroll en
  // horizontal cuando no caben todas.
  return (
    <div className="mb-2 min-w-0 overflow-x-auto rounded-full bg-white/[0.08] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      <div
        role="tablist"
        aria-label={t("liveTV.categoriesAria", { defaultValue: "Categorías" })}
        data-glass-host=""
        className="relative isolate inline-flex w-max items-center gap-1 rounded-full p-1"
      >
        <GlassLens value={active} orientation="horizontal" />
        {order.map((cat) => {
          const count = counts[cat] ?? 0;
          const isActive = active === cat;
          if (cat !== "all" && count === 0 && !isActive) return null;
          const swatch = categoryAccent[cat];
          return (
            <button
              key={cat}
              type="button"
              role="tab"
              aria-selected={isActive}
              onClick={() => onChange(cat)}
              className={[
                "relative inline-flex h-8 shrink-0 items-center gap-2 rounded-full px-3.5 text-[13px] font-semibold whitespace-nowrap outline-none select-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-accent [[data-glass-moving]_&]:transition-none",
                isActive
                  ? "text-white [[data-glass-traveling]_&]:text-neutral-400"
                  : "text-neutral-400 hover:text-white",
              ].join(" ")}
            >
              {isActive && (
                <span
                  aria-hidden="true"
                  data-glass-highlight=""
                  className="absolute inset-0 rounded-full bg-neutral-700 [[data-glass-moving]_&]:opacity-0"
                />
              )}
              <span
                className="relative z-20 size-1.5 rounded-full"
                style={{
                  backgroundColor: swatch,
                  boxShadow: cat === "all" ? `0 0 6px ${swatch}` : undefined,
                }}
                aria-hidden="true"
              />
              <span className="relative z-20">
                {t(`liveTV.category.${cat}`, {
                  defaultValue: defaultLabel(cat),
                })}
              </span>
              <span className="relative z-20 font-mono text-[10px] tabular-nums opacity-60">
                {count}
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

/**
 * defaultLabel provides Spanish fallbacks that match the diseño/ prototype
 * when i18n keys are missing. The app's real i18n files should supersede
 * these.
 */
function defaultLabel(cat: CategoryFilter): string {
  switch (cat) {
    case "all":
      return "Todos";
    case "no-signal":
      return "Sin señal";
    case "general":
      return "General";
    case "news":
      return "Informativos";
    case "sports":
      return "Deportes";
    case "movies":
      return "Películas";
    case "music":
      return "Música";
    case "entertainment":
      return "Entretenimiento";
    case "kids":
      return "Infantiles";
    case "culture":
      return "Cultura";
    case "documentaries":
      return "Documentales";
    case "international":
      return "Internacional";
    case "travel":
      return "Viajes";
    case "religion":
      return "Religión";
    case "adult":
      return "Adultos";
  }
}
