import { useTranslation } from "react-i18next";
import { GlassPills } from "@/components/common/GlassPills";
import type { ChannelCategory } from "@/api/types";
import { CATEGORY_FILTER_ORDER } from "./categoryOrder";
import { categoryLabel } from "./categoryLabels";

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

  return (
    <GlassPills
      className="mb-2"
      label={t("liveTV.categoriesAria", { defaultValue: "Categorías" })}
      value={active}
      onChange={onChange}
      options={order
        .filter((cat) => cat === "all" || cat === active || (counts[cat] ?? 0) > 0)
        .map((cat) => ({
          value: cat,
          label: (
            <>
              <span
                className="size-1.5 rounded-full"
                style={{
                  backgroundColor: categoryAccent[cat],
                  boxShadow: cat === "all" ? `0 0 6px ${categoryAccent[cat]}` : undefined,
                }}
                aria-hidden="true"
              />
              {categoryLabel(cat, t)}
              <span className="font-mono text-[10px] tabular-nums opacity-60">{counts[cat] ?? 0}</span>
            </>
          ),
        }))}
    />
  );
}
