import { useEffect, useRef } from "react";
import type { RefObject } from "react";
import { api } from "@/api/client";
import type { PeerProgressItem } from "@/api/types";

const PROGRESS_SAVE_INTERVAL = 10_000;
const TICKS_PER_SECOND = 10_000_000;

// saveProgress guarda la posición actual del vídeo (en el servidor local
// también para items de amigos: federation_progress). No escribe a mitad
// de un seek: currentTime aún es la muestra de antes del salto y el
// "seguir viendo" volvería a la posición vieja. Tampoco al acabar: lo marca
// como visto useVideoPlaybackEvents, y guardar una posición lo desmarcaba.
function saveProgress(
  video: HTMLVideoElement,
  itemId: string,
  peerId: string | undefined,
  peerItem: PeerProgressItem | undefined,
  keepalive: boolean,
): void {
  if (video.currentTime <= 0 || video.seeking || video.ended) return;
  const positionTicks = Math.floor(video.currentTime * TICKS_PER_SECOND);
  const opts = keepalive ? { keepalive: true } : undefined;
  if (peerId) {
    const durationTicks =
      Number.isFinite(video.duration) && video.duration > 0
        ? Math.floor(video.duration * TICKS_PER_SECOND)
        : 0;
    api
      .updatePeerItemProgress(
        peerId,
        itemId,
        { position_ticks: positionTicks, duration_ticks: durationTicks, item: peerItem },
        opts,
      )
      .catch(() => {});
  } else {
    api.updateProgress(itemId, { position_ticks: positionTicks }, opts).catch(() => {});
  }
}

// useProgressReporter periodically saves the player's position and
// fires one final save on unmount. Pass `peerId` when playing a
// federated item -- progress routes through the federation_progress
// table on the LOCAL server (the origin peer never learns who is
// watching, only that something is being streamed).
export function useProgressReporter(
  videoRef: RefObject<HTMLVideoElement | null>,
  itemId: string,
  peerId?: string,
  peerItem?: PeerProgressItem,
  // HubPlay TV: verlo en la tele no deja "Seguir viendo" a medias.
  enabled = true,
): void {
  // En ref: cambia de identidad en cada render y no debe reiniciar el timer.
  const peerItemRef = useRef(peerItem);
  useEffect(() => {
    peerItemRef.current = peerItem;
  });
  const progressTimerRef = useRef<ReturnType<typeof setInterval>>(0 as never);

  // Periodic progress save
  useEffect(() => {
    if (!enabled) return;
    progressTimerRef.current = setInterval(() => {
      const video = videoRef.current;
      if (!video || video.paused) return;
      saveProgress(video, itemId, peerId, peerItemRef.current, false);
    }, PROGRESS_SAVE_INTERVAL);

    return () => clearInterval(progressTimerRef.current);
  }, [videoRef, itemId, peerId, enabled]);

  // PB-18: el cleanup de unmount de React NO corre al cerrar la
  // pestaña o navegar fuera de la SPA — se perdían hasta 10s siempre,
  // y "pauso → seekeo → cierro" perdía el seek entero (el interval
  // salta las muestras en pausa). Dos disparadores extra con la misma
  // escritura: `pagehide` (con keepalive, sobrevive al unload — el
  // mismo patrón que useStreamSessionCleanup) y `pause` (ancla la
  // posición en cuanto el usuario suelta el play; ahí video.paused ya
  // es true así que el interval nunca la habría guardado).
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !enabled) return;

    const onPageHide = () => saveProgress(video, itemId, peerId, peerItemRef.current, true);
    const onPause = () => saveProgress(video, itemId, peerId, peerItemRef.current, false);
    window.addEventListener("pagehide", onPageHide);
    video.addEventListener("pause", onPause);
    return () => {
      window.removeEventListener("pagehide", onPageHide);
      video.removeEventListener("pause", onPause);
    };
  }, [videoRef, itemId, peerId, enabled]);

  // Save final progress on unmount. videoRef.current must be captured at
  // effect-mount time (per react-hooks/exhaustive-deps) — by the time the
  // cleanup runs, React may have already nulled the ref. Since the parent
  // only creates the <video> once and passes the same ref for the
  // component's lifetime, capturing at mount gives us the correct node.
  //
  // `keepalive: true` is what makes this race-proof. Without it, the user
  // closing the tab (or React unmounting because of navigation) aborts
  // the in-flight fetch and the final position is lost. With it, the
  // browser commits the request to the network stack and lets it ride
  // out independently of the page's lifecycle. Payload is < 200 bytes,
  // well under the 64 KiB keepalive cap.
  useEffect(() => {
    const video = videoRef.current;
    return () => {
      if (video && enabled) saveProgress(video, itemId, peerId, peerItemRef.current, true);
    };
    // Deps included properly: if itemId/peerId change mid-flight (rare
    // — the parent doesn't recycle the player across items), the cleanup
    // persists the OLD progress before the new effect captures fresh
    // refs. Same end result as the previous empty-deps version, and
    // satisfies the React Compiler's "all rules of React" requirement.
  }, [videoRef, itemId, peerId, enabled]);
}
