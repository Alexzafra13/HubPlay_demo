import type { QueryClient } from "@tanstack/react-query";
import { queryKeys } from "../queryKeys";

/** Todo lo que cambia al importar la lista o la guía de una biblioteca: los
 *  canales, sus programas, los fallos, lo que no tiene guía y los contadores
 *  del panel. Un solo sitio: cada botón invalidaba su propio trozo y los
 *  contadores se quedaban con los números de antes. */
export function invalidateLiveTvLibrary(qc: QueryClient, libraryId: string) {
  for (const queryKey of [
    queryKeys.libraries, // también la ficha y el nº de canales
    ["channels"],
    ["bulk-schedule"],
    queryKeys.libraryEPGSources(libraryId),
    queryKeys.channelsWithoutEPG(libraryId),
    queryKeys.unhealthyChannels(libraryId),
    queryKeys.channelHealthSummary(libraryId),
    queryKeys.scheduledJobs(libraryId),
  ]) {
    void qc.invalidateQueries({ queryKey });
  }
}
