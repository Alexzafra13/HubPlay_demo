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
  const onRefreshed = (data: { library_id?: string }) => {
    if (data.library_id) invalidateLiveTvLibrary(queryClient, data.library_id);
  };
  useEventStream("playlist.refreshed", onRefreshed);
  useEventStream("epg.updated", onRefreshed);
}
