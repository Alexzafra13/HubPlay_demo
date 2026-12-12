// Búsquedas recientes del usuario en este navegador: lo primero que se ve
// al abrir el buscador, como en Netflix o Apple TV.

const KEY = "hubplay.recentSearches";
const MAX = 8;

export function getRecentSearches(): string[] {
  try {
    const raw: unknown = JSON.parse(localStorage.getItem(KEY) ?? "[]");
    return Array.isArray(raw) ? raw.filter((q): q is string => typeof q === "string") : [];
  } catch {
    return [];
  }
}

function save(list: string[]) {
  try {
    localStorage.setItem(KEY, JSON.stringify(list));
  } catch {
    // Sin almacenamiento (modo privado lleno): no se recuerdan, nada más.
  }
}

/** La pone la primera; sin duplicados (mayúsculas aparte) y como mucho MAX. */
export function addRecentSearch(query: string): string[] {
  const q = query.trim();
  if (!q) return getRecentSearches();
  const next = [q, ...getRecentSearches().filter((x) => x.toLowerCase() !== q.toLowerCase())].slice(0, MAX);
  save(next);
  return next;
}

export function removeRecentSearch(query: string): string[] {
  const next = getRecentSearches().filter((x) => x !== query);
  save(next);
  return next;
}

export function clearRecentSearches(): string[] {
  save([]);
  return [];
}
