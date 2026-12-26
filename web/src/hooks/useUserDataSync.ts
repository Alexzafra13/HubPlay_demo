import { useQueryClient, type QueryClient, type QueryKey } from "@tanstack/react-query";
import { useEventStream } from "./useEventStream";
import { queryKeys } from "@/api/queryKeys";

// Per-item keys (item(id), progress(id)) are only worth invalidating when
// some component actually fetched them — otherwise we are scheduling a
// refetch on a query nobody observes, which still costs a predicate match
// per pending invalidation. Global rails (continue-watching, next-up,
// favorites) are different: Home consumes them on every login, so they
// must always be marked stale regardless of the active route.
function invalidateIfCached(qc: QueryClient, queryKey: QueryKey) {
  if (qc.getQueryData(queryKey) !== undefined) {
    qc.invalidateQueries({ queryKey });
  }
}

interface UserDataEvent {
  item_id?: string;
  completed?: boolean;
}

/**
 * Lo visto, el progreso y los favoritos cambiados en otro aparato se
 * refrescan aquí. Se monta una vez en AppLayout: vale para cualquier página.
 */
export function useUserDataSync({ enabled = true }: { enabled?: boolean } = {}) {
  const queryClient = useQueryClient();

  const onProgress = ({ item_id, completed }: UserDataEvent) => {
    if (!item_id) return;
    invalidateIfCached(queryClient, queryKeys.item(item_id));
    void queryClient.invalidateQueries({ queryKey: queryKeys.continueWatching });
    // Pasado el 90 % el servidor lo da por visto y toca el siguiente.
    if (completed) void queryClient.invalidateQueries({ queryKey: queryKeys.nextUp });
  };
  const onPlayed = ({ item_id }: UserDataEvent) => {
    if (!item_id) return;
    invalidateIfCached(queryClient, queryKeys.item(item_id));
    void queryClient.invalidateQueries({ queryKey: queryKeys.continueWatching });
    void queryClient.invalidateQueries({ queryKey: queryKeys.nextUp });
  };
  const onFavorite = ({ item_id }: UserDataEvent) => {
    if (item_id) invalidateIfCached(queryClient, queryKeys.item(item_id));
  };

  useEventStream("user.progress.updated", onProgress, enabled);
  useEventStream("user.played.toggled", onPlayed, enabled);
  useEventStream("user.favorite.toggled", onFavorite, enabled);
}
