import { useSyncExternalStore } from "react";

// Pantalla táctil (dedo como puntero principal): móviles y tabletas.
const QUERY = "(pointer: coarse)";

export function useCoarsePointer(): boolean {
  return useSyncExternalStore(
    (onChange) => {
      const mql = window.matchMedia(QUERY);
      mql.addEventListener("change", onChange);
      return () => mql.removeEventListener("change", onChange);
    },
    () => window.matchMedia(QUERY).matches,
    () => false,
  );
}
