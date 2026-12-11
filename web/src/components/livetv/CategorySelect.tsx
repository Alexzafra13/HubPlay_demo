import { useTranslation } from "react-i18next";
import { GlassSelect } from "@/components/common/GlassSelect";
import type { CategoryFilter } from "./CategoryChips";
import { CATEGORY_FILTER_ORDER } from "./categoryOrder";
import { categoryLabel } from "./categoryLabels";

// Filtro de categoría de la TV: desplegable de cristal con el número de
// canales de cada una (las vacías no salen).
export function CategorySelect({
  value,
  counts,
  onChange,
  className = "h-10 w-32 rounded-full px-4 sm:w-52",
}: {
  value: CategoryFilter;
  counts: Record<CategoryFilter, number>;
  onChange: (value: CategoryFilter) => void;
  className?: string;
}) {
  const { t } = useTranslation();
  const options = CATEGORY_FILTER_ORDER.filter((c) => c === "all" || (counts[c] ?? 0) > 0 || c === value).map((c) => ({
    value: c,
    label: `${categoryLabel(c, t)} · ${counts[c] ?? 0}`,
  }));
  return (
    <GlassSelect
      label={t("liveTV.categoriesAria", { defaultValue: "Categorías" })}
      value={value}
      onChange={(v) => onChange(v as CategoryFilter)}
      options={options}
      className={className}
    />
  );
}
