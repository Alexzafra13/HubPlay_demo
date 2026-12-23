import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "@/api/client";
import { queryKeys, useItem } from "@/api/hooks";
import type { ItemDetail, PlaybackMethod } from "@/api/types";
import type { PlayChoice } from "@/components/media/useTrackChoice";
import { useAudioLang } from "@/components/online/audioLang";
import { pickAudioStreamIndex } from "@/utils/playbackPrefs";
import { useNextEpisode } from "./useNextEpisode";

// HLS protocol map shared between initial play and auto-advance.
const PLAYBACK_METHOD_MAP: Record<string, PlaybackMethod> = {
  DirectPlay: "direct_play",
  DirectStream: "direct_stream",
  Transcode: "transcode",
};

export interface PlayerSourceInfo {
  playbackMethod: PlaybackMethod;
  masterPlaylistUrl: string | null;
  directUrl: string | null;
  // Resolved audio stream index for the player's audio menu (lets
  // the in-player switcher mark the active option without having
  // to re-derive the language match).
  audioStreamIndex: number;
  // Per-type index of the subtitle currently being burned into the
  // video frames. -1 = no burn-in (the player is either off-subs or
  // riding a native HLS sub track). Carried in the URL as
  // ?subtitle=N so the manager session key + session-restart paths
  // pick up the same value. Drives the picker's "selected"
  // indicator for burn-in entries (PGS / DVDSUB / ASS).
  burnSubtitleIndex: number;
  /** Calidades que ofrece el menú. */
  qualities: string[];
  /** La elegida ("720p"); null = automática. */
  quality: string | null;
  // Subtítulo de texto elegido en la ficha antes de reproducir (índice
  // absoluto del stream): el reproductor arranca con él puesto.
  initialTextSubtitleIndex?: number;
  // Seconds to seek to once the new manifest attaches. Set when
  // the user switches audio dub mid-playback so the next master
  // load resumes at the same playhead. Undefined for fresh plays.
  startPosition?: number;
}

// resolvePlayerSource hits /stream/:id/info and turns the response
// into the URL pair the VideoPlayer expects (master.m3u8 OR direct,
// never both). Pulled out so the initial-play and auto-advance flows
// share one canonical mapping.
//
// The query string carries:
//   - ?audio=N for the user's preferred-language pick (-1 = file default)
//   - ?subtitle=N for an active PGS / DVDSUB / ASS burn-in (-1 = off)
//   - ?shared=1 en un canal de HubPlay TV: la misma conversión para todos
//   - ?quality=720p si se elige calidad: el servidor convierte aunque el
//     navegador sepa reproducir el fichero, que es como de verdad baja
//
// Both go through the master playlist so the manager session key
// and the per-variant URLs hls.js fetches all agree on the same
// session — without this, an ABR switch would lose the burn-in (or
// the dub) silently.
export async function resolvePlayerSource(itemId: string, audioStreamIndex: number, burnSubtitleIndex: number, { shared = false, quality: wanted = null }: { shared?: boolean; quality?: string | null } = {}): Promise<PlayerSourceInfo> {
  const info = await api.getStreamInfo(itemId);
  // La del episodio anterior puede no existir en este.
  const quality = wanted && info.profiles.includes(wanted) ? wanted : null;
  let method: PlaybackMethod = PLAYBACK_METHOD_MAP[info.method] ?? "transcode";
  // El fichero tal cual suena con su pista por defecto y el navegador no sabe
  // cambiarla: un MP4 dual sonaba en inglés aunque se eligiera español.
  if (method === "direct_play" && audioStreamIndex >= 0 && audioStreamIndex !== info.default_audio) {
    method = "direct_stream";
  }
  // Burn-in requires a transcode session (overlay needs decoded
  // frames). Force the method so a DirectPlay-eligible file still
  // routes through the master playlist when the user has picked a
  // burnable subtitle. The backend already upgrades the decision in
  // startSessionSlow; doing the same here keeps the URL pair correct.
  if (burnSubtitleIndex >= 0 && method === "direct_play") {
    method = "transcode";
  }
  if (quality) method = "transcode";
  const params: string[] = [];
  if (audioStreamIndex >= 0) params.push(`audio=${audioStreamIndex}`);
  if (burnSubtitleIndex >= 0) params.push(`subtitle=${burnSubtitleIndex}`);
  if (shared) params.push("shared=1");
  if (quality) params.push(`quality=${quality}`);
  const query = params.length > 0 ? `?${params.join("&")}` : "";
  return {
    playbackMethod: method,
    masterPlaylistUrl:
      method !== "direct_play" ? `/api/v1/stream/${itemId}/master.m3u8${query}` : null,
    directUrl: method === "direct_play" ? `/api/v1/stream/${itemId}/direct` : null,
    audioStreamIndex,
    burnSubtitleIndex,
    qualities: info.profiles,
    quality,
  };
}

// Audio-stream-index resolution lives in the playback hook because
// it depends on both the per-item media_streams list AND the user's
// global preference. Returns -1 when there's no preference, when the
// item has no audio streams matching it, or when the source isn't
// (yet) loaded.
export async function resolveAudioStreamIndex(itemId: string, preferredLang: string): Promise<number> {
  if (!preferredLang) return -1;
  try {
    const item = await api.getItem(itemId);
    return pickAudioStreamIndex(item.media_streams, preferredLang);
  } catch {
    return -1;
  }
}

// Session teardown. The server's idle reaper still fires after
// IdleTimeout (~90s), but we shouldn't make every closed tab burn
// CPU + slot budget waiting for it. The api.stopStreamSession helper
// sets keepalive: true on the underlying fetch so the request
// survives page unload (chrome / firefox / safari all support that
// for short bodies, which matches our no-body DELETE exactly), and
// goes through the CSRF-aware request path so the middleware doesn't
// 403 the cleanup. When the page is alive (close player button,
// episode switch) the same call works as a normal request.
async function cleanupSession(itemId: string): Promise<void> {
  try {
    await api.stopStreamSession(itemId);
  } catch {
    // Cleanup is best-effort; ignore network/auth errors.
  }
}

interface UsePlaybackArgs {
  /** The detail page's primary item id (URL param). Used as the
   *  default playback target when handlePlay is called without an
   *  explicit override. */
  pageItemId: string | undefined;
}

interface PlayerOverlayState {
  showPlayer: boolean;
  playerInfo: PlayerSourceInfo | null;
  /** The item currently playing in the overlay. Diverges from
   *  pageItemId when the user clicks an episode row on a season
   *  detail page. */
  playingItemId: string | null;
  playError: string | null;
}

interface NextUpInfo {
  title: string;
  seasonNumber: number | null | undefined;
  episodeNumber: number | null | undefined;
  posterUrl: string | null | undefined;
  backdropUrl: string | null | undefined;
}

export interface UsePlaybackResult extends PlayerOverlayState {
  /** Trigger inline playback. Pass an episode id to play that one
   *  instead of the page's default item (used by EpisodeRow on
   *  season pages). */
  handlePlay: (targetId?: string, choice?: PlayChoice) => Promise<void>;
  /** Hooked into VideoPlayer.onEnded — finds the next
   *  episode and advances to it without closing the overlay. */
  handlePlayerEnded: () => void;
  /** Hooked into VideoPlayer.onClose — tears the overlay down and
   *  fires a session DELETE so the backend transcoder isn't left
   *  buffering ahead for nothing. */
  handleClosePlayer: () => Promise<void>;
  /** Hooked into VideoPlayer.onAudioStreamSelected. Re-resolves the
   *  master playlist with `?audio=<streamIndex>` and primes the
   *  player to resume at `resumeAtSeconds` once the new manifest
   *  attaches. Same item id throughout — it's a swap, not an
   *  advance. */
  switchAudioStream: (streamIndex: number, resumeAtSeconds: number) => Promise<void>;
  /** Hooked into VideoPlayer.onBurnSubtitleSelected. Same shape as
   *  switchAudioStream but for PGS / DVDSUB / ASS burn-in: re-resolves
   *  the master with `?subtitle=<perTypeIndex>` (or clears it via
   *  burnSubtitleIndex=-1) and primes a resume at the current
   *  playhead so the user doesn't notice the seam. */
  switchBurnSubtitle: (subtitleIndex: number, resumeAtSeconds: number) => Promise<void>;
  /** Lo mismo para la calidad; null vuelve a la automática. */
  switchQuality: (quality: string | null, resumeAtSeconds: number) => Promise<void>;
  /** Up-next promo card data for the player overlay. undefined when
   *  there's no next episode. */
  nextUpInfo: NextUpInfo | undefined;
  /** Detalle del item EN REPRODUCCIÓN (≠ item de la página cuando se
   *  reproduce un episodio desde la temporada/serie o tras un
   *  auto-advance). Los props per-item del player (pistas, capítulos,
   *  segments, duración, título) deben salir de aquí — del item de la
   *  página salían vacíos en esos flujos (una temporada no tiene
   *  media_streams) y stale tras el auto-advance. undefined mientras
   *  carga o cuando no hay nada sonando. */
  playingItem: ItemDetail | undefined;
}

/**
 * usePlayback — owns the inline-player overlay lifecycle for the
 * item-detail page.
 *
 * Responsibilities:
 *   - Show/hide the VideoPlayer overlay.
 *   - Resolve the right HLS / direct URL for the chosen item.
 *   - Track which item is currently playing (may differ from the
 *     page's URL id when an episode row is clicked on a season page).
 *   - Auto-advance to the next episode on `onEnded`.
 *   - Prefetch the next episode's detail so the up-next overlay has
 *     a warm cache.
 *   - DELETE the streaming session on close + on retarget so the
 *     backend transcoder doesn't keep producing segments for an
 *     overlay nobody is watching.
 *
 * Pulled out of `ItemDetail.tsx` because the playback state machine
 * is independent of the page's render: a future Live TV inline
 * surface, a mobile mini-player, or a continue-watching overlay
 * could reuse this hook unchanged.
 */
export function usePlayback({
  pageItemId,
}: UsePlaybackArgs): UsePlaybackResult {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  // Reading the preference here (rather than inside resolvePlayerSource)
  // keeps the helper a pure async function — easier to memoise and
  // test — and means we re-resolve when the user changes their
  // audio language between episodes without juggling closures.
  // Sin idioma elegido en Ajustes, el de la app: si no, sonaba la pista
  // que el fichero marca por defecto (casi siempre el inglés).
  const preferredAudio = useAudioLang();

  const [showPlayer, setShowPlayer] = useState(false);
  const [playerInfo, setPlayerInfo] = useState<PlayerSourceInfo | null>(null);
  const [playError, setPlayError] = useState<string | null>(null);
  const [playingItemId, setPlayingItemId] = useState<string | null>(null);
  const isPlayingRef = useRef(false);

  // Detalle del item en reproducción. Antes los datos per-item del
  // player venían del item de la PÁGINA, que solo coincide con el que
  // suena cuando se reproduce desde la página del propio episodio.
  // Reproducir desde la fila de episodios de la temporada, desde el
  // "Seguir viendo" de la serie, o encadenar con auto-advance dejaba
  // el player sin selector de audio/subtítulos, sin skip-intro y sin
  // "siguiente episodio". Cache-hit gratis: handlePlay siembra esta
  // query y el prefetch del siguiente episodio la calienta de antemano.
  const { data: playingItem } = useItem(playingItemId ?? "");

  const cleanup = useCallback(async (itemId: string) => {
    await cleanupSession(itemId);
    isPlayingRef.current = false;
  }, []);

  const handlePlay = useCallback(
    async (targetId?: string, choice?: PlayChoice) => {
      const playId = targetId ?? pageItemId;
      if (!playId) return;
      setPlayError(null);

      try {
        if (isPlayingRef.current && playingItemId) {
          await cleanup(playingItemId);
        }
        const audioIdx =
          choice?.audioIndex ?? (await resolveAudioStreamIndex(playId, preferredAudio));
        const sub = choice?.subtitle;
        const source = await resolvePlayerSource(playId, audioIdx, sub?.kind === "burn" ? sub.index : -1);

        // Resume from the saved playhead when there's progress on
        // record AND the item isn't already marked as fully watched
        // — otherwise hitting "Reproducir" on a finished episode
        // would jump straight to the credits, which feels worse
        // than starting over. We read the position off the item's
        // user_data (same shape the Continue Watching rail consumes)
        // so the resume offset matches what the rail's progress bar
        // is showing the user. Best-effort: if the lookup fails we
        // just start at zero.
        let startPosition: number | undefined;
        try {
          // fetchQuery (no api.getItem directo) para sembrar la cache
          // que useItem(playingItemId) lee arriba: el player monta con
          // las pistas/capítulos/segments del item ya disponibles en
          // vez de un primer render con pickers vacíos.
          const it = await queryClient.fetchQuery({
            queryKey: queryKeys.item(playId),
            queryFn: () => api.getItem(playId),
            staleTime: 5 * 60 * 1000,
          });
          const ticks = it.user_data?.progress?.position_ticks ?? 0;
          if (ticks > 0 && !it.user_data?.played) {
            startPosition = ticks / 10_000_000;
          }
        } catch {
          // Best-effort.
        }

        isPlayingRef.current = true;
        setPlayingItemId(playId);
        setPlayerInfo({
          ...source,
          startPosition,
          initialTextSubtitleIndex: sub?.kind === "text" ? sub.absIndex : undefined,
        });
        setShowPlayer(true);
      } catch {
        setPlayError(t("itemDetail.playbackError"));
      }
    },
    [pageItemId, playingItemId, cleanup, preferredAudio, queryClient, t],
  );

  // Next-episode lookup. Used both to prefetch its item data when
  // the current episode starts playing (warmer cache for the auto-
  // advance round-trip) and to feed the up-next overlay so it knows
  // what to promote when the current video ends.
  const nextEpisode = useNextEpisode(playingItem);

  useEffect(() => {
    if (!nextEpisode) return;
    void queryClient.prefetchQuery({
      queryKey: queryKeys.item(nextEpisode.id),
      queryFn: () => api.getItem(nextEpisode.id),
      staleTime: 5 * 60 * 1000,
    });
  }, [nextEpisode, queryClient]);

  const nextUpInfo = useMemo<NextUpInfo | undefined>(() => {
    if (!nextEpisode) return undefined;
    return {
      title: nextEpisode.title,
      seasonNumber: nextEpisode.season_number,
      episodeNumber: nextEpisode.episode_number,
      posterUrl: nextEpisode.poster_url,
      backdropUrl: nextEpisode.backdrop_url,
    };
  }, [nextEpisode]);

  // Latest playerInfo is read inside the swap callbacks so an audio
  // switch preserves the active burn-in subtitle (and vice versa).
  // Using a ref instead of including playerInfo in the dependency
  // list keeps the callback identity stable — the player props
  // can't churn just because the playhead nudged.
  const playerInfoRef = useRef<PlayerSourceInfo | null>(null);
  useEffect(() => {
    playerInfoRef.current = playerInfo;
  }, [playerInfo]);

  // Cambiar de pista o de calidad es volver a abrir el mismo vídeo en el mismo punto. Si
  // falla se queda la que sonaba, en vez de echar al usuario a la ficha.
  const switchTracks = useCallback(
    async (
      change: Partial<Pick<PlayerSourceInfo, "audioStreamIndex" | "burnSubtitleIndex" | "quality">>,
      resumeAtSeconds: number,
    ) => {
      const current = playerInfoRef.current;
      if (!playingItemId || !current) return;
      const { audioStreamIndex, burnSubtitleIndex, quality } = { ...current, ...change };
      try {
        const source = await resolvePlayerSource(playingItemId, audioStreamIndex, burnSubtitleIndex, { quality });
        const wasHls = !!current.masterPlaylistUrl;
        setPlayerInfo({ ...source, startPosition: resumeAtSeconds });
        // Entre variantes HLS el servidor para la anterior; al pasar al
        // fichero tal cual no se entera, y seguía convirtiendo 5 minutos.
        if (wasHls && !source.masterPlaylistUrl) await cleanupSession(playingItemId);
      } catch {
        // Ver arriba.
      }
    },
    [playingItemId],
  );

  const switchAudioStream = useCallback(
    (streamIndex: number, resumeAtSeconds: number) =>
      switchTracks({ audioStreamIndex: streamIndex }, resumeAtSeconds),
    [switchTracks],
  );

  const switchBurnSubtitle = useCallback(
    (subtitleIndex: number, resumeAtSeconds: number) =>
      switchTracks({ burnSubtitleIndex: subtitleIndex }, resumeAtSeconds),
    [switchTracks],
  );

  const switchQuality = useCallback(
    (quality: string | null, resumeAtSeconds: number) => switchTracks({ quality }, resumeAtSeconds),
    [switchTracks],
  );

  const handlePlayerEnded = useCallback(() => {
    if (!playingItemId || !nextEpisode) return;
    const nextEp = nextEpisode;

    setPlayingItemId(nextEp.id);
    void (async () => {
      try {
        if (isPlayingRef.current && playingItemId) {
          await cleanup(playingItemId);
        }
        const audioIdx = await resolveAudioStreamIndex(nextEp.id, preferredAudio);
        // Auto-advance to the next episode clears any burn-in choice:
        // a PGS / ASS pick on the current episode rarely makes sense
        // for the next one (different release, different streams).
        // -1 lets the next episode start clean. La calidad sí se queda: la
        // conexión sigue siendo la misma.
        const quality = playerInfoRef.current?.quality;
        const source = await resolvePlayerSource(nextEp.id, audioIdx, -1, { quality });
        isPlayingRef.current = true;
        setPlayerInfo(source);
      } catch {
        setShowPlayer(false);
        setPlayerInfo(null);
      }
    })();
  }, [playingItemId, nextEpisode, cleanup, preferredAudio]);

  const handleClosePlayer = useCallback(async () => {
    setShowPlayer(false);
    setPlayerInfo(null);
    setPlayingItemId(null);
    if (playingItemId || pageItemId) {
      await cleanup(playingItemId || pageItemId!);
    }
  }, [pageItemId, playingItemId, cleanup]);

  return {
    showPlayer,
    playerInfo,
    playingItemId,
    playError,
    nextUpInfo,
    playingItem,
    handlePlay,
    handlePlayerEnded,
    handleClosePlayer,
    switchAudioStream,
    switchBurnSubtitle,
    switchQuality,
  };
}
