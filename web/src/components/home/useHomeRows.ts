import { useMemo } from "react";
import { useHomeLayout, useMyPreferences, useOnlineHome, useUserPreference } from "@/api/hooks";
import { homeRows, rowsFromLayout, type HomeRow } from "./homeRows";

const PREF_KEY = "home.rows";

/** Las filas de Inicio de la persona, y cómo guardarlas. `rows` es undefined
 *  hasta saber si las tiene a su gusto: así no salta el orden al cargar. */
export function useHomeRows() {
  const prefs = useMyPreferences();
  const online = useOnlineHome();
  const [saved, save] = useUserPreference<HomeRow[] | null>(PREF_KEY, null);
  // Solo hasta que guarde algo aquí: lo que tuviera apagado en la lista larga.
  const before = useHomeLayout({ enabled: prefs.isSuccess && saved === null });
  const loading = prefs.isLoading || before.isLoading;

  const rows = useMemo(
    () => (loading ? undefined : homeRows(saved ?? (before.data ? rowsFromLayout(before.data) : []), online.data)),
    [loading, saved, before.data, online.data],
  );
  return { rows, online: online.data, save, reset: () => save([]), isError: prefs.isError, refetch: prefs.refetch };
}
