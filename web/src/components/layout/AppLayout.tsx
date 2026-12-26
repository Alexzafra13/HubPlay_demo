import { Suspense } from "react";
import { Outlet, useLocation } from "react-router";
import { TopBar } from "./TopBar";
import { MobileTabBar } from "./MobileTabBar";
import { usePlaylistRefreshEvents } from "@/hooks/usePlaylistRefreshEvents";
import { useUserDataSync } from "@/hooks/useUserDataSync";
import { ErrorBoundary } from "@/components/common";
import { useLiveTvPlayer } from "@/store/liveTvPlayer";
import { lazyWithRetry } from "@/utils/lazyWithRetry";

// Trae hls.js (un tercio de lo que bajaba la app al abrir, también en el
// login): solo cuando hay un canal puesto.
const MiniPlayer = lazyWithRetry(() =>
  import("@/components/livetv/MiniPlayer").then((m) => ({ default: m.MiniPlayer })),
);

// ─── AppLayout ──────────────────────────────────────────────────────────────

export function AppLayout() {
  const location = useLocation();
  const watchingChannel = useLiveTvPlayer((s) => s.channel !== null);
  // App-wide listener for IPTV M3U refresh completion. Mounted here so
  // every authenticated route picks up backend invalidations regardless
  // of which page kicked off the import (or whether the kick came from
  // the scheduler with no UI at all). See hook docstring for rationale.
  usePlaylistRefreshEvents();

  // Cross-device watch state sync — when the same user updates progress
  // / favourites / played on another device, the SSE stream tells us
  // and we invalidate the right TanStack queries so the UI catches up.
  // Mounts at the shell so it works regardless of the active route.
  useUserDataSync();

  return (
    /*
     * No `bg-bg-base` on this wrapper — the body has it globally
     * (see styles/globals.css). Painting it again here would cover
     * any fixed-positioned z<0 backdrop a route renders (e.g.
     * ItemDetail's ambient-aurora canvas), since the static wrapper
     * paints in z=auto over the negative-z siblings. Keeping the
     * layout transparent lets per-route backgrounds show through.
     */
    <div className="min-h-viewport font-sans">
      {/* TopBar — full-width fixed at the top (z-40). Owns brand,
          center MainNav (desktop), search, avatar dropdown. */}
      <TopBar />

      {/* Móvil: barra de pestañas de cristal abajo (sustituye al drawer). */}
      <MobileTabBar />

      {/* Main content — full width below the topbar. No sidebar means
          no horizontal margin gymnastics; pages get the entire viewport. */}
      <main
        className="px-4 pb-28 md:px-6 md:pb-6"
        style={{ paddingTop: "var(--topbar-height)" }}
      >
        {/* Error boundary POR RUTA: un crash de render en una página se
            contiene aquí dentro, así el shell (TopBar / drawer / mini-
            player / navegación) sobrevive y el usuario puede irse a otra
            sección en vez de quedarse con la app en blanco. El `key` por
            pathname remonta el boundary al navegar, limpiando el error
            automáticamente sin que el usuario tenga que pulsar "Try again".
            El boundary global de App.tsx queda como red de seguridad para
            crashes del propio shell. */}
        <ErrorBoundary key={location.pathname}>
          <Outlet />
        </ErrorBoundary>
      </main>

      {/* Mini-player — fixed bottom-right, lives at the shell level so
          it survives navigation between routes. Renders nothing when
          either nothing is playing or the full overlay is up. */}
      {watchingChannel && (
        <Suspense>
          <MiniPlayer />
        </Suspense>
      )}
    </div>
  );
}
