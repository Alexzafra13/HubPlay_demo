import type { CategoryFilter } from "./CategoryChips";

// Nombre de cada categoría, con el texto en español si falta la clave.
export function categoryLabel(
  cat: CategoryFilter,
  t: (k: string, o: { defaultValue: string }) => string,
): string {
  return t(`liveTV.category.${cat}`, { defaultValue: defaultLabel(cat) });
}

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
