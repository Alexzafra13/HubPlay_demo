import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { usePeerItemChildren } from "@/api/hooks/federation";
import { federationItemToMediaItem } from "@/api/federationAdapter";
import { Spinner } from "@/components/common";
import { EpisodeRow } from "@/components/media";
import type { FederationRemoteItem } from "@/api/types";

interface Props {
  peerId: string;
  seriesId: string;
  /** Temporada que se abre al entrar (la del episodio de "Seguir viendo"). */
  initialSeason?: number;
  onPlayEpisode: (episode: FederationRemoteItem) => void;
}

// Los especiales (temporada 0) van al final, como en la app de TV.
function bySeason(a: FederationRemoteItem, b: FederationRemoteItem): number {
  const na = a.season_number ?? 999;
  const nb = b.season_number ?? 999;
  return (na === 0 ? 998 : na) - (nb === 0 ? 998 : nb);
}

function byEpisode(a: FederationRemoteItem, b: FederationRemoteItem): number {
  return (a.episode_number ?? 9999) - (b.episode_number ?? 9999);
}

// Temporadas y episodios de una serie de un amigo.
export function PeerSeriesEpisodes({ peerId, seriesId, initialSeason, onPlayEpisode }: Props) {
  const { t } = useTranslation();
  const children = usePeerItemChildren(peerId, seriesId);
  const seasons = useMemo(
    () => (children.data?.items ?? []).filter((c) => c.type === "season").sort(bySeason),
    [children.data],
  );
  // Serie sin temporadas: los episodios cuelgan directamente de ella.
  const flatEpisodes = useMemo(
    () => (children.data?.items ?? []).filter((c) => c.type === "episode").sort(byEpisode),
    [children.data],
  );

  const [picked, setPicked] = useState<string | null>(null);
  const seasonId =
    picked ??
    (seasons.find((s) => s.season_number === initialSeason) ?? seasons[0])?.id ??
    "";
  const seasonEpisodes = usePeerItemChildren(peerId, seasonId);
  const episodes = useMemo(
    () =>
      seasons.length > 0
        ? (seasonEpisodes.data?.items ?? []).filter((c) => c.type === "episode").sort(byEpisode)
        : flatEpisodes,
    [seasons.length, seasonEpisodes.data, flatEpisodes],
  );

  if (children.isLoading) {
    return (
      <div className="flex justify-center py-8">
        <Spinner size="md" />
      </div>
    );
  }
  if (children.isError) {
    return <p className="text-sm text-error">{t("peers.episodesFailed")}</p>;
  }
  if (seasons.length === 0 && flatEpisodes.length === 0) return null;

  const play = (id: string) => {
    const ep = episodes.find((e) => e.id === id);
    if (ep) onPlayEpisode(ep);
  };

  return (
    <section id="episodes" className="flex flex-col gap-4">
      <h2 className="text-lg font-semibold text-text-primary">{t("itemDetail.episodes")}</h2>
      {seasons.length > 1 && (
        <div className="flex flex-wrap gap-2">
          {seasons.map((s) => (
            <button
              key={s.id}
              type="button"
              aria-pressed={s.id === seasonId}
              onClick={() => setPicked(s.id)}
              className={
                s.id === seasonId
                  ? "rounded-full bg-accent px-3 py-1.5 text-sm font-medium text-white"
                  : "rounded-full border border-border px-3 py-1.5 text-sm text-text-secondary hover:bg-bg-elevated"
              }
            >
              {s.title}
            </button>
          ))}
        </div>
      )}
      {seasons.length > 0 && seasonEpisodes.isLoading ? (
        <div className="flex justify-center py-6">
          <Spinner size="md" />
        </div>
      ) : (
        <div className="flex flex-col gap-2">
          {episodes.map((ep) => (
            <EpisodeRow key={ep.id} item={federationItemToMediaItem(ep)} onPlay={play} />
          ))}
        </div>
      )}
    </section>
  );
}
