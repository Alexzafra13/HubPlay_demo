import { describe, expect, it } from "vitest";
import { nextUpToMediaItem, toMediaItem } from "@/api/mediaItem";
import type { OnlineProgress, PeerContinueWatchingItem } from "@/api/types";
import { continueEntries } from "./continueEntries";

const nextUp = (id: string, series: string, at: string) =>
  nextUpToMediaItem({
    id, episode_title: `Episodio ${id}`, season_number: 1, episode_number: 2, duration_ticks: 1,
    series_id: series, series_title: series, series_backdrop_url: "/fondo", last_played_at: at,
  });

describe("continueEntries", () => {
  it("junta lo de aquí, lo online, lo de amigos y el siguiente episodio, por fecha", () => {
    const local = toMediaItem({
      id: "e1", type: "episode", title: "A medias", series_id: "dark",
      user_data: {
        progress: { position_ticks: 1, percentage: 10, audio_stream_index: null, subtitle_stream_index: null },
        is_favorite: false, played: false, play_count: 0, last_played_at: "2026-12-20T10:00:00Z",
      },
    });
    const entries = continueEntries({
      local: [local],
      // De "dark" ya hay uno a medias: el siguiente no sale.
      nextUp: [nextUp("e2", "dark", "2026-12-24T10:00:00Z"), nextUp("s2", "suits", "2026-12-22T10:00:00Z")],
      online: [{ type: "movie", title_id: "tt1", title: "O", updated_at: "2026-12-21T10:00:00Z" } as OnlineProgress],
      peers: [{ id: "p1", peer_id: "ana", last_played_at: "2026-12-23T10:00:00Z" } as PeerContinueWatchingItem],
    });
    expect(entries.map((e) => e.kind)).toEqual(["peer", "next", "online", "local"]);
  });

  it("el siguiente episodio trae su título y, sin fotograma, el fondo de la serie", () => {
    // Antes la tarjeta de "Siguiente" salía sin nombre.
    expect(nextUp("s2", "suits", "")).toMatchObject({ type: "episode", title: "Episodio s2", backdrop_url: "/fondo" });
  });
});
