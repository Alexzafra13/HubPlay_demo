import type { PeerProgressItem } from "@/api/types";
import type { UpNextInfo } from "./UpNextOverlay";

export interface VideoPlayerProps {
  itemId: string;
  /**
   * When set, `itemId` is the remote item id on the named peer and
   * progress reporting routes through `/me/peers/{peerId}/items/{itemId}/progress`
   * (federation_progress) instead of the local user_data path. Local
   * playback omits this prop.
   */
  peerId?: string;
  /**
   * Federation stream session id returned by StartPeerStreamSession.
   * Set together with `peerId` for federated playback. Used to fetch
   * the federated subtitle list (master.m3u8 doesn't carry embedded
   * sub tracks across the federation boundary, so we surface them
   * via a session-scoped JSON endpoint and ride a `<track>` element
   * for the picked one — same plumbing as external subs).
   */
  peerStreamSessionId?: string;
  /** Con qué pinta el servidor este item de un amigo en "Seguir viendo". */
  peerItem?: PeerProgressItem;
  masterPlaylistUrl: string | null;
  directUrl: string | null;
  playbackMethod: string;
  startPosition?: number;
  /** false en HubPlay TV: verlo en la tele no guarda por dónde vas. */
  reportProgress?: boolean;
  knownDuration?: number;
  title?: string;
  /**
   * Optional title-treatment logo URL (the same TMDb-sourced PNG the
   * hero / detail surfaces show). When present the player top-bar
   * renders it instead of the plain text title — matches what the
   * user already saw on the way into playback. Falls back to `title`
   * text when missing.
   */
  logoUrl?: string;
  /**
   * Optional backdrop image to render full-bleed BEHIND the <video>
   * element until the first frame paints. Closes the "black screen
   * for 2-5 s while ffmpeg produces the first segment" gap — same
   * Jellyfin / Plex pattern: the user sees the title artwork during
   * the prep window, fades to video on playback start. Pulled by
   * the parent from the same `item.backdrop_url` the detail page
   * already had.
   */
  backdropUrl?: string;
  /**
   * Optional next-item metadata. When provided alongside `onEnded`,
   * the player shows an "Up Next" countdown overlay when the video
   * finishes instead of triggering the callback immediately. The
   * countdown gives the user a visible chance to cancel auto-advance
   * (Plex/Netflix behaviour).
   */
  nextUp?: UpNextInfo;
  /** Favorito del item en reproducción (corazón de la barra). Ausente
   *  onToggleFavorite = superficie sin user-data (peer) → oculto. */
  isFavorite?: boolean;
  onToggleFavorite?: () => void;
  /**
   * Chapter markers to render as ticks on the seek bar. Each entry's
   * `startSeconds` is the chapter start in seconds (the parent does
   * the ticks → seconds conversion so VideoPlayer doesn't have to
   * know about the backend tick convention).
   */
  chapters?: Array<{ startSeconds: number; title: string }>;
  /**
   * Skip-intro / skip-credits / skip-recap markers from the
   * backend's segment detector. When `currentTime` falls inside a
   * range we render a floating "Saltar intro" / "Saltar créditos"
   * button bottom-right; clicking it sets `currentTime` to the
   * segment end. Confidence below 0.7 is filtered out at this
   * boundary so low-quality detector results never auto-surface
   * a button.
   */
  segments?: import("@/api/types").EpisodeSegment[];
  /**
   * Audio MediaStream rows from the DB (already filtered to
   * type === "audio"). Used to enrich the audio track picker labels
   * with codec + channel count ("English · TrueHD 7.1") instead of
   * the bare `name` hls.js exposes ("English"). Optional — without
   * it the picker falls back to the bare name.
   */
  audioStreams?: import("@/api/types").MediaStream[];
  /**
   * Per-type index of the currently-active audio stream. Drives the
   * picker's "selected" indicator. -1 = file default (whichever
   * `is_default` audio the muxer flagged); the picker resolves that
   * to the matching DB row so the user still sees a check mark.
   * Default -1 keeps existing call sites working without ceremony.
   */
  audioStreamIndex?: number;
  /**
   * Click-to-switch audio mid-playback. Player passes the picked
   * stream's per-type index + the current playhead time so the
   * parent can re-resolve the master with `?audio=N&start=<seconds>`
   * and remount us. When this prop is absent the picker falls back
   * to hls.js's setAudioTrack — which only works if the master.m3u8
   * exposes multiple in-stream tracks (atypical for HubPlay).
   */
  onAudioStreamSelected?: (
    streamIndex: number,
    currentTimeSeconds: number,
  ) => void;
  /**
   * Subtitle MediaStream rows from the DB (already filtered to
   * type === "subtitle"). Used to enumerate PGS / DVDSUB / ASS
   * tracks that the browser can't render natively; entries with
   * `IsBurnableSubtitleCodec`-matching codecs appear in the picker
   * tagged "integrado", and picking one re-mounts the player with
   * `?subtitle=N` so the backend overlays the sub into the video.
   * Optional — without it the picker only surfaces native HLS subs
   * (SRT / WebVTT).
   */
  subtitleStreams?: import("@/api/types").MediaStream[];
  /**
   * Per-type index of the subtitle currently being burned in.
   * -1 = no burn-in (the user has either no sub picked or is on a
   * native HLS sub track). Drives the picker's "selected" indicator
   * for burn-in entries so the user sees the active row checked.
   */
  burnSubtitleIndex?: number;
  /** Subtítulo de texto con el que arrancar (índice absoluto del
   *  stream), elegido en la ficha antes de reproducir. */
  initialTextSubtitleIndex?: number;
  /**
   * Click-to-burn subtitle mid-playback. Same shape as
   * onAudioStreamSelected — the parent rebuilds the master URL
   * with `?subtitle=N` and primes a resume at the playhead so the
   * seam between sessions is invisible. Passing -1 clears the
   * burn-in. Without this prop the burn-in entries don't appear
   * in the picker (the user can't act on them).
   */
  onBurnSubtitleSelected?: (
    subtitleIndex: number,
    currentTimeSeconds: number,
  ) => void;
  /** Calidades a elegir y la elegida (null = automática). Elegir vuelve a
   *  abrir el vídeo en el mismo punto, como el audio. Sin esto (servidor de un
   *  amigo) el menú ofrece las variantes de la playlist. */
  qualities?: string[];
  quality?: string | null;
  onQualitySelected?: (quality: string | null, currentTimeSeconds: number) => void;
  onClose: () => void;
  onEnded?: () => void;
}

// ─── Component ───────────────────────────────────────────────────────────────
