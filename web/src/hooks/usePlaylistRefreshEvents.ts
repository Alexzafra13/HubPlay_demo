import { useQueryClient } from "@tanstack/react-query";
import { invalidateLiveTvLibrary } from "@/api/hooks/livetv-cache";
import { useEventStream } from "./useEventStream";

/**
 * Refresca la TV en vivo cuando el servidor termina de importar una lista o
 * una guía, la haya lanzado quien la haya lanzado: el programador, otra
 * pestaña o este mismo admin antes de irse a otra página (la importación
 * dura minutos y el botón ya no está montado para enterarse).
 *
 * Montado una vez en AppLayout, para todas las páginas con sesión.
 */
export function usePlaylistRefreshEvents() {
  const queryClient = useQueryClient();
  const onRefreshed = (raw: string) => {
    let libraryId: string | undefined;
    try {
      libraryId = (JSON.parse(raw) as { data?: { library_id?: string } }).data?.library_id;
    } catch {
      return; // Trama malformada: se ignora.
    }
    if (libraryId) invalidateLiveTvLibrary(queryClient, libraryId);
  };
  useEventStream("playlist.refreshed", onRefreshed);
  useEventStream("epg.updated", onRefreshed);
}
