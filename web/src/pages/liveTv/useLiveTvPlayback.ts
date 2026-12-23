import { useCallback, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router";
import type { Channel, HubTVChannelNow } from "@/api/types";
import { useLiveTvPlayer } from "@/store/liveTvPlayer";
import { hubtvId, isHubTV } from "./hubtvChannels";

/** Qué canal suena: abrir, previsualizar, zapping, Esc y enlace directo. */
export function useLiveTvPlayback({
  channels,
  iptvChannels,
  hubById,
}: {
  channels: Channel[];
  iptvChannels: Channel[];
  hubById: Map<string, HubTVChannelNow>;
}) {
  const [searchParams, setSearchParams] = useSearchParams();
  // Canal de HubPlay TV abierto.
  const [hubtvChannel, setHubtvChannel] = useState<HubTVChannelNow | null>(null);

  // ── Player overlay (lives in the global LiveTV player store so it
  //    survives navigation as a corner mini-player) ────────────────
  const playingChannel = useLiveTvPlayer((s) => s.channel);
  const overlayExpanded = useLiveTvPlayer((s) => s.expanded);
  const openPlayerStore = useLiveTvPlayer((s) => s.open);
  const selectChannel = useLiveTvPlayer((s) => s.select);
  const collapsePlayer = useLiveTvPlayer((s) => s.collapse);
  const surfNext = useLiveTvPlayer((s) => s.surfNext);
  const surfPrev = useLiveTvPlayer((s) => s.surfPrev);

  // Esc collapses the overlay to the corner mini-player (audio keeps
  // going) — explicit "stop" lives on the mini-player's X button.
  useEffect(() => {
    if (!playingChannel || !overlayExpanded) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") collapsePlayer();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [playingChannel, overlayExpanded, collapsePlayer]);

  // Channel surfing keyboard — ↑/↓ walks `surfList` (which the page
  // keeps in sync with the user's currently-visible filtered list, see
  // the effect below). Only active while the overlay is up; the corner
  // mini-player intentionally doesn't surf so a user navigating other
  // pages doesn't accidentally switch channels.
  useEffect(() => {
    if (!playingChannel || !overlayExpanded) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        surfNext();
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        surfPrev();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [playingChannel, overlayExpanded, surfNext, surfPrev]);

  // Plex-style click model:
  //   - `selectPreview`: click on a channel card / EPG row puts the
  //     channel in the hero (preview) and does NOT escalate to
  //     fullscreen. Used by every "pick a channel" surface.
  //   - `openPlayer`: explicit "Reproducir" / "Expandir" action
  //     (hero play button, deep-link from /live-tv?channel=X). Goes
  //     fullscreen.
  // Both seed the surf list with whichever subset the user is
  // currently browsing so ↑/↓ matches what they're seeing.
  // Un canal de HubPlay TV no tiene stream: se abre con su reproductor.
  // El zapping (↑/↓) es solo entre los IPTV.
  const openHubTV = useCallback(
    (ch: Channel) => {
      const c = hubById.get(ch.id);
      setHubtvChannel(c ?? { id: hubtvId(ch), name: ch.name, number: ch.number, color: ch.logo_bg });
    },
    [hubById],
  );
  const selectPreview = useCallback(
    (ch: Channel, surfList?: Channel[]) => {
      if (isHubTV(ch)) return openHubTV(ch);
      selectChannel(ch, (surfList ?? channels).filter((c) => !isHubTV(c)));
    },
    [selectChannel, channels, openHubTV],
  );
  const openPlayer = useCallback(
    (ch: Channel, surfList?: Channel[]) => {
      if (isHubTV(ch)) return openHubTV(ch);
      openPlayerStore(ch, (surfList ?? channels).filter((c) => !isHubTV(c)));
    },
    [openPlayerStore, channels, openHubTV],
  );
  // Deep-link: ?channel=<id> lands here from the Home page's "En
  // directo ahora" rail (and from any other surface that routes
  // straight into a specific channel). Opens the player as soon as
  // the channel list is hydrated, then strips the param from the
  // URL so a back-nav or refresh doesn't re-trigger.
  //
  // Defensive notes (post 2026-05-03 freeze bug):
  //   1. `channels` from useLiveTvData is a fresh array ref on every
  //      render (no stable identity), so `openPlayer` — which has
  //      `channels` in its deps — also rebuilds each render. Without
  //      a guard the effect re-enters and re-fires `openPlayer` and
  //      `setSearchParams` on every render until the strip lands,
  //      which in React 19 concurrent mode can spiral into a freeze.
  //   2. `handledChannelRef` makes the deep-link strictly idempotent
  //      per `channelParam` value; we also reset it when the param
  //      clears so a *future* navigation back to ?channel=<sameId>
  //      still fires.
  //   3. If the channel isn't in the hydrated list yet (race with
  //      query cache), we wait — we do NOT strip the param, so the
  //      next render with a fuller list can resolve it.
  const channelParam = searchParams.get("channel");
  const handledChannelRef = useRef<string | null>(null);
  useEffect(() => {
    if (!channelParam) {
      handledChannelRef.current = null;
      return;
    }
    if (handledChannelRef.current === channelParam) return;
    // Solo canales IPTV: los de HubPlay TV no se abren por enlace.
    if (iptvChannels.length === 0) return; // wait for channels to load
    const ch = iptvChannels.find((c) => c.id === channelParam);
    if (!ch) return; // channel not in list yet — keep waiting
    handledChannelRef.current = channelParam;
    openPlayerStore(ch, iptvChannels);
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        next.delete("channel");
        return next;
      },
      { replace: true },
    );
  }, [channelParam, iptvChannels, openPlayerStore, setSearchParams]);

  return {
    playingChannel,
    overlayExpanded,
    closePlayer: collapsePlayer,
    selectPreview,
    openPlayer,
    hubtvChannel,
    setHubtvChannel,
  };
}
