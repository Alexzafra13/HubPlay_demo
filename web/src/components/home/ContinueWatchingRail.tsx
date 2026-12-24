import { useTranslation } from "react-i18next";
import {
  useContinueWatching,
  useMarkPlayed,
  useNextUp,
  useRemoveFromContinueWatching,
} from "@/api/hooks";
import { usePeerContinueWatching } from "@/api/hooks/federation";
import { useDeleteOnlineProgress, useOnlineContinue } from "@/api/hooks/online";
import { Skeleton } from "@/components/common";
import { OnlineContinueCard } from "@/components/online/OnlineContinueCard";
import { continueEntries } from "./continueEntries";
import { HomeRail } from "./HomeRail";
import { LandscapeCard } from "./LandscapeCard";
import { hrefFor, peerToMediaItem } from "./peerContinueWatching";
import { WIDE_ITEM } from "./railSizes";

/** Lo que está a medias (aquí, online y en servidores amigos) y el episodio
 *  que toca de cada serie; lo último visto, primero. */
export function ContinueWatchingRail() {
  const { t } = useTranslation();
  const local = useContinueWatching();
  const nextUp = useNextUp();
  const online = useOnlineContinue();
  const peers = usePeerContinueWatching();
  const markPlayed = useMarkPlayed();
  const remove = useRemoveFromContinueWatching();
  const removeOnline = useDeleteOnlineProgress();

  if (local.isLoading || nextUp.isLoading) {
    return (
      <HomeRail title={t("home.continueWatching")}>
        {Array.from({ length: 5 }, (_, i) => (
          <div key={i} className={WIDE_ITEM}>
            <Skeleton variant="rectangular" className="aspect-[16/9] w-full rounded-md" />
            <Skeleton variant="text" width="80%" className="mt-2" />
          </div>
        ))}
      </HomeRail>
    );
  }

  const entries = continueEntries({
    local: local.data ?? [],
    nextUp: nextUp.data ?? [],
    online: online.data ?? [],
    peers: peers.data ?? [],
  });
  if (entries.length === 0) return null;

  return (
    <HomeRail title={t("home.continueWatching")}>
      {entries.map((e) => {
        switch (e.kind) {
          case "online":
            return (
              <OnlineContinueCard
                key={`online:${e.item.type}:${e.item.title_id}`}
                entry={e.item}
                onRemove={(o) => removeOnline.mutate({ type: o.type, id: o.title_id })}
              />
            );
          case "peer":
            return (
              <LandscapeCard
                key={`peer:${e.item.peer_id}:${e.item.id}`}
                item={peerToMediaItem(e.item)}
                href={hrefFor(e.item)}
                peerName={e.item.peer_name}
              />
            );
          default:
            // autoPlay: al pulsar arranca donde se quedó, sin pasar por la ficha.
            return (
              <LandscapeCard
                key={e.item.id}
                item={e.item}
                autoPlay
                onMarkWatched={(item) => markPlayed.mutate(item.id)}
                // Un episodio sin empezar no está a medias: no hay nada que quitar.
                onRemove={e.kind === "local" ? (item) => remove.mutate(item.id) : undefined}
              />
            );
        }
      })}
    </HomeRail>
  );
}
