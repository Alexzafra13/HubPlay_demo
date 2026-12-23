import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useAddChannelFavorite, useChannelFavoriteIDs, useRemoveChannelFavorite } from "@/api/hooks";
import type { Channel, EPGProgram } from "@/api/types";
import { HubTVPlayer } from "@/components/hubtv/HubTVPlayer";
import {
  CountrySelector,
  DiscoverView,
  LiveTvSkeleton,
  PlayerOverlay,
  ProgramDetailModal,
  getNowPlaying,
  useHeroSpotlight,
} from "@/components/livetv";
import { useGuideFocus } from "@/components/livetv/guideFocus";
import { useGuide, useGuideNow } from "@/components/livetv/useGuide";
import { countByCategory, filterChannels, groupByCategory } from "./liveTv/channelLists";
import { useHubTVLive } from "./liveTv/hubtvChannels";
import { LiveTvHome } from "./liveTv/LiveTvHome";
import { useLiveTvData } from "./liveTv/useLiveTvData";
import { useLiveTvFilters } from "./liveTv/useLiveTvFilters";
import { useLiveTvPlayback } from "./liveTv/useLiveTvPlayback";

/**
 * TV en vivo: dos superficies, Inicio (¿qué echan ahora?, LiveTvHome) y
 * Explorar (todos los canales por categorías, DiscoverView). La página solo
 * une las piezas; datos, filtros, reproducción y listas viven en ./liveTv.
 */
export default function LiveTV() {
  const { t } = useTranslation();

  // Data layer (parallel fetch + flatten) lives in useLiveTvData so
  // this page only orchestrates URL state, player overlay, favourites,
  // and rendering. Replaces ~60 lines of inline useQueries + useMemo
  // chains that mixed data-shape concerns with view orchestration.
  const {
    liveTvLibraries,
    channels: iptvChannels,
    channelsLoading,
    librariesLoading,
    unhealthyChannels,
    onAir,
    continueWatching,
  } = useLiveTvData();
  // HubPlay TV va como un canal más: delante, en la misma lista y guía.
  const hub = useHubTVLive(t("admin.hubtv.continuity"));
  const channels = useMemo(() => [...hub.channels, ...iptvChannels], [hub.channels, iptvChannels]);

  const { tab, category, search, favoritesOnly, setCategory } = useLiveTvFilters();

  const {
    playingChannel,
    overlayExpanded,
    closePlayer,
    selectPreview,
    openPlayer,
    hubtvChannel,
    setHubtvChannel,
  } = useLiveTvPlayback({ channels, iptvChannels, hubById: hub.byId });

  // ── Program detail modal ─────────────────────────────────────────
  // Opened from EPGGrid by clicking a programme cell; closes when
  // the user dismisses or clicks "Ver canal ahora" (which also opens
  // the player). Keeping both pieces of state independent so the
  // modal close-out animates separately from the overlay open.
  const [detail, setDetail] = useState<{
    channel: Channel;
    program: EPGProgram;
  } | null>(null);
  const openProgramDetail = useCallback(
    (ch: Channel, p: EPGProgram) => setDetail({ channel: ch, program: p }),
    [],
  );
  const closeProgramDetail = useCallback(() => setDetail(null), []);
  // Lo que va después del programa de la ficha.
  const detailStart = detail ? new Date(detail.program.start_time).getTime() : 0;
  const detailEnd = detail ? new Date(detail.program.end_time).getTime() : 0;
  const detailGuide = useGuide(
    detail ? [detail.channel.id] : [],
    { from: detailStart, to: detailEnd + 6 * 3_600_000 },
    { known: hub.schedule },
  );

  // Al salir de la página se suelta lo fijado en la guía.
  const pinGuide = useGuideFocus((s) => s.pin);
  const hoverGuide = useGuideFocus((s) => s.hover);
  useEffect(
    () => () => {
      pinGuide(null);
      hoverGuide(null);
    },
    [pinGuide, hoverGuide],
  );

  // ── Favorites ────────────────────────────────────────────────────
  // The IDs query powers the ♥ state on every ChannelCard; we keep it
  // as a Set for O(1) lookups inside render.
  const { data: favoriteIDs } = useChannelFavoriteIDs();
  const favoriteSet = useMemo(
    () => new Set(favoriteIDs ?? []),
    [favoriteIDs],
  );
  const addFavorite = useAddChannelFavorite();
  const removeFavorite = useRemoveChannelFavorite();
  const toggleFavorite = useCallback(
    (channelId: string) => {
      if (favoriteSet.has(channelId)) {
        removeFavorite.mutate(channelId);
      } else {
        addFavorite.mutate(channelId);
      }
    },
    [favoriteSet, addFavorite, removeFavorite],
  );

  const counts = useMemo(() => countByCategory(channels), [channels]);
  // Inicio lista lo filtrado; Explorar, además, solo los favoritos si se pide.
  const filteredChannels = useMemo(() => filterChannels(channels, category, search), [channels, category, search]);
  const channelsByCategory = useMemo(
    () => groupByCategory(favoritesOnly ? filteredChannels.filter((c) => favoriteSet.has(c.id)) : filteredChannels),
    [filteredChannels, favoritesOnly, favoriteSet],
  );

  // Hero spotlight — preference, silent fallback and mode options live
  // in the dedicated hook so this page stays focused on layout.
  const onAirIds = useMemo(
    () => [...hub.channels.map((c) => c.id), ...(onAir?.channel_ids ?? [])],
    [hub.channels, onAir],
  );
  const {
    channels: heroChannels,
    label: heroAutoLabel,
    mode: heroMode,
    setMode: setHeroMode,
  } = useHeroSpotlight({ channels, onAirIds, favoriteSet });
  const heroGuide = useGuideNow(tab === "explorar" && !playingChannel ? heroChannels.map((c) => c.id) : [], {
    known: hub.schedule,
  });
  // La del canal que suena: su ficha enseña también lo que viene después.
  const playingGuide = useGuideNow(playingChannel ? [playingChannel.id] : [], {
    known: hub.schedule,
    whileWatching: true,
    hours: 12,
  });

  // Effective hero feed: when the user has clicked a channel (Plex
  // pattern → preview without fullscreen), the hero shows that
  // channel. Otherwise we fall back to the auto-curated spotlight.
  // The label flips to "Selected" so the user knows the hero is
  // mirroring their click, not a curated suggestion.
  const heroItems = useMemo(() => {
    if (playingChannel) {
      return [
        {
          channel: playingChannel,
          nowPlaying: getNowPlaying(playingGuide[playingChannel.id]),
        },
      ];
    }
    return heroChannels.map((c) => ({ channel: c, nowPlaying: getNowPlaying(heroGuide[c.id]) }));
  }, [playingChannel, playingGuide, heroChannels, heroGuide]);
  const heroLabel = playingChannel
    ? t("liveTV.heroLabelSelected", { defaultValue: "Canal seleccionado" })
    : heroAutoLabel;

  // Sin guía (o aún cargando), todos: un canal activo emite siempre y el
  // contador no se queda en 0.
  const liveNowCount = onAir?.count ? onAir.count + hub.channels.length : channels.length;

  // ── Loading + empty states ───────────────────────────────────────
  // Skeleton (vs. centred Spinner) so the user gets a silhouette of
  // the final layout straight away — perceived performance is much
  // better when the page chrome is visible during fetch.
  if (librariesLoading || channelsLoading) {
    return <LiveTvSkeleton />;
  }

  const hubtvPlayer = hubtvChannel && (
    <HubTVPlayer
      channel={hubtvChannel}
      channels={[...hub.byId.values()]}
      onSwitch={setHubtvChannel}
      onClose={() => setHubtvChannel(null)}
    />
  );

  if (channels.length === 0) {
    return <CountrySelector hasLibrary={liveTvLibraries.length > 0} />;
  }

  // Header overlay for the hero — page title + counters. Lifted into
  // the hero so the spotlight hugs the TopBar instead of sitting under
  // a separate stripe.
  const heroHeaderOverlay = (
    <div>
      <h1 className="flex items-center gap-2 text-xl font-semibold text-tv-fg-0 drop-shadow-md md:text-2xl">
        <span className="inline-flex size-2.5 animate-pulse rounded-full bg-tv-live shadow-[0_0_8px_var(--tv-live)]" />
        {t('liveTV.title')}
      </h1>
      <p className="mt-1 text-xs text-tv-fg-1 drop-shadow">
        <b className="text-tv-fg-0">{channels.length}</b> {t('liveTV.channels')} ·{" "}
        <b className="text-tv-fg-0">{liveNowCount}</b> {t('liveTV.liveNow')}
      </p>
    </div>
  );

  return (
    <section
      data-theme="tv"
      // Small top breathing room (pt-3) so the hero feels close to the
      // global TopBar without looking sliced off at the top edge.
      // No `data-accent` override — the section inherits the global
      // platform accent (teal) instead of the previous lime so the
      // active state on chips, the now-line and the live-cell ring
      // match the buttons elsewhere in the app.
      className="-mx-4 flex flex-col gap-6 px-4 pb-10 pt-3 md:-mx-6 md:px-6"
    >
      {/* Page-level subnav and search live in the GLOBAL TopBar so
          /live-tv keeps the same chrome as the rest of the app:
          - the global SearchBar already filter-mode mirrors `?q=` on
            this route (FILTER_ROUTES in SearchBar.tsx)
          - Inicio / Explorar are reachable via the "TV en vivo"
            dropdown in MainNav. We don't redraw a second nav strip
            here.
          - Hero settings (the gear) and the favourites filter live
            inside their respective surfaces (hero overlay / Explorar
            chips), not as a bar across the top. */}

      {tab === "inicio" && (
        <LiveTvHome
          channels={filteredChannels}
          scheduleByChannel={hub.schedule}
          activeChannel={playingChannel ?? filteredChannels[0] ?? channels[0] ?? null}
          playingChannel={playingChannel}
          category={category}
          counts={counts}
          onCategoryChange={setCategory}
          favoriteSet={favoriteSet}
          onToggleFavorite={toggleFavorite}
          onPlay={(ch) => openPlayer(ch, filteredChannels)}
          onProgramDetail={openProgramDetail}
          header={heroHeaderOverlay}
        />
      )}

      {tab === "explorar" && (
        <DiscoverView
          heroItems={heroItems}
          heroLabel={heroLabel}
          counts={counts}
          category={category}
          onCategoryChange={setCategory}
          channelsByCategory={channelsByCategory}
          scheduleByChannel={hub.schedule}
          // Same Plex pattern as the EPG: card click previews on
          // the hero, the hero's play button is the fullscreen action.
          onOpen={selectPreview}
          favoriteSet={favoriteSet}
          onToggleFavorite={toggleFavorite}
          unhealthyChannels={unhealthyChannels}
          continueWatching={continueWatching}
          // Hero overlay/title only on Explorar when we keep the
          // spotlight (we hide it here when the user is filtering by
          // favourites — the favourites toggle replaces the hero as
          // the dominant signal).
          heroHeaderOverlay={favoritesOnly ? undefined : heroHeaderOverlay}
          heroMode={favoritesOnly ? "off" : heroMode}
          onHeroModeChange={setHeroMode}
          // Same double-decode guard as Inicio: suppress the hero's muted
          // preview when the channel is already live in the mini-player.
          heroLivePreview={!playingChannel}
        />
      )}

      {hubtvPlayer}

      {playingChannel && overlayExpanded && (
        <PlayerOverlay
          channel={playingChannel}
          allChannels={iptvChannels}
          scheduleByChannel={playingGuide}
          isFavorite={favoriteSet.has(playingChannel.id)}
          onToggleFavorite={() => toggleFavorite(playingChannel.id)}
          onClose={closePlayer}
          onSelectChannel={openPlayer}
        />
      )}

      <ProgramDetailModal
        isOpen={detail !== null}
        onClose={closeProgramDetail}
        program={detail?.program ?? null}
        channel={detail?.channel ?? null}
        // Up-next list: programmes on the same channel that start
        // AFTER the selected one ends, capped at 3. The schedule
        // cache is already ordered by start_time on the backend
        // (`ORDER BY start_time ASC`), so we don't re-sort here.
        upNext={
          detail
            ? (detailGuide[detail.channel.id] ?? [])
                .filter(
                  (p) =>
                    new Date(p.start_time).getTime() >=
                    new Date(detail.program.end_time).getTime(),
                )
                .slice(0, 3)
            : []
        }
        onWatch={() => {
          if (!detail) return;
          const ch = detail.channel;
          closeProgramDetail();
          openPlayer(ch);
        }}
      />
    </section>
  );
}
