import { useEffect, useRef, useState, type RefObject } from "react";
import Hls from "hls.js";
import { api } from "@/api/client";
import type { AudioTrack } from "@/components/player/audioTracks";
import { pickByLanguage, requestOf, STALL_MS, TORRENT_STALL_MS } from "./onlinePhase";
import type { OnlineSource } from "./useOnlineSource";

/**
 * Engancha la fuente al <video> (hls.js o directo) y la suelta al cambiar o
 * cerrar. Devuelve las pistas de audio de una lista .m3u8 con varias.
 */
export function useSourceAttach(videoRef: RefObject<HTMLVideoElement | null>, source: OnlineSource) {
  const { phase, setPhase, candidates, next, langRef, clearSkipNote } = source;
  const { idx, play, audio: audioReq, start: startReq, force: forceReq } = requestOf(phase);
  const hlsRef = useRef<Hls | null>(null);
  const [hlsAudio, setHlsAudio] = useState<{ tracks: AudioTrack[]; current: number }>({ tracks: [], current: -1 });

  // Engancharla al <video>; cualquier fallo o un atasco → la siguiente.
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !play) return;
    let hls: Hls | null = null;
    // Con conversión el servidor ya empieza en play.start; si no (directo
    // o lista del add-on), el salto lo hace el reproductor.
    // De corrido no se puede empezar en otro punto: desde el principio.
    const resume = play.start === undefined && !play.sequential ? (startReq ?? 0) : 0;
    const failWhy = (why: string) => () => next(idx, (play.start ?? 0) + video.currentTime || startReq, forceReq, why);
    const fail = failWhy("error");
    const stallMs = candidates[idx]?.torrent ? TORRENT_STALL_MS : STALL_MS;
    const stall = window.setTimeout(failWhy("atasco"), stallMs);
    // Lo mismo a mitad: si se queda esperando datos y no llegan, otra
    // fuente. En pausa no espera nada.
    let midStall: number | undefined;
    const onWaiting = () => {
      window.clearTimeout(midStall);
      midStall = window.setTimeout(failWhy("atasco"), stallMs);
    };
    const onMoving = () => window.clearTimeout(midStall);
    video.addEventListener("waiting", onWaiting);
    video.addEventListener("playing", onMoving);
    video.addEventListener("timeupdate", onMoving);
    video.addEventListener("pause", onMoving);
    const ok = () => {
      window.clearTimeout(stall);
      clearSkipNote();
    };
    const seekResume = () => {
      if (resume > 0) video.currentTime = resume;
    };
    video.addEventListener("loadeddata", ok);
    // Una conversión del servidor (no la lista del add-on) se para en
    // cuanto se deja de ver: al cerrar, cambiar de fuente o de página, y
    // al cerrar la pestaña o la app (pagehide). Si no, ffmpeg seguía 5 min
    // bajando y escribiendo.
    // Un torrent en directo no se convierte, pero ocupa sitio en el cupo.
    const direct = play.mode === "direct" && candidates[idx]?.torrent ? candidates[idx].key : undefined;
    const session = /^\/api\/v1\/addons\/hls\/([^/]+)\//.exec(play.url)?.[1] ?? direct;
    let stopped = false;
    const stopSession = () => {
      if (!session || stopped) return;
      stopped = true;
      void api.addonStop(session).catch(() => {});
    };
    window.addEventListener("pagehide", stopSession);
    // hls.js antes que el HLS nativo (como useHls): el de Chrome no aguanta
    // la lista que crece mientras ffmpeg convierte y corta la reproducción.
    if (play.mode === "hls" && Hls.isSupported()) {
      const h = new Hls({
        // La lista es EVENT: sin esto hls.js la trata como directo y
        // empieza cerca del final de lo convertido, no al principio.
        startPosition: resume,
        backBufferLength: 90,
        // ffmpeg arranca en frío: el primer byte de un segmento tarda.
        fragLoadPolicy: {
          default: {
            maxTimeToFirstByteMs: 30000,
            maxLoadTimeMs: 120000,
            timeoutRetry: { maxNumRetry: 4, retryDelayMs: 1000, maxRetryDelayMs: 8000 },
            errorRetry: { maxNumRetry: 6, retryDelayMs: 1000, maxRetryDelayMs: 8000 },
          },
        },
      });
      let recovered = false;
      h.on(Hls.Events.ERROR, (_e, data) => {
        // Salto atrás a algo que el servidor borró por falta de disco: la
        // misma fuente, convertida otra vez desde ahí.
        if (data.response?.code === 410) {
          setPhase({
            kind: "trying", idx, audio: audioReq, start: (play.start ?? 0) + video.currentTime, force: forceReq, why: "salto",
          });
          return;
        }
        if (!data.fatal) return;
        // Un error de medio suele arreglarse reenganchando; una vez.
        if (data.type === Hls.ErrorTypes.MEDIA_ERROR && !recovered) {
          recovered = true;
          h.recoverMediaError();
          return;
        }
        fail();
      });
      // Listas .m3u8 de add-ons con varias pistas de audio (EXT-X-MEDIA).
      h.on(Hls.Events.MANIFEST_PARSED, () => {
        const tracks = h.audioTracks.map((a, i) => ({ id: i, name: a.name || a.lang || `Audio ${i + 1}`, lang: a.lang ?? "" }));
        if (tracks.length < 2) return;
        const pick = pickByLanguage(tracks, langRef.current);
        if (pick >= 0) h.audioTrack = pick;
        setHlsAudio({ tracks, current: pick >= 0 ? pick : h.audioTrack });
      });
      h.loadSource(play.url);
      h.attachMedia(video);
      hls = h;
      hlsRef.current = h;
    } else {
      // Sin hls.js, el error del <video> es la única señal de fallo.
      video.addEventListener("error", fail);
      video.addEventListener("loadedmetadata", seekResume, { once: true });
      video.src = play.url;
    }
    void video.play().catch(() => {}); // el autoplay puede pedir un toque
    return () => {
      window.clearTimeout(stall);
      window.clearTimeout(midStall);
      video.removeEventListener("waiting", onWaiting);
      video.removeEventListener("playing", onMoving);
      video.removeEventListener("timeupdate", onMoving);
      video.removeEventListener("pause", onMoving);
      video.removeEventListener("loadeddata", ok);
      video.removeEventListener("error", fail);
      video.removeEventListener("loadedmetadata", seekResume);
      hls?.destroy();
      hlsRef.current = null;
      setHlsAudio({ tracks: [], current: -1 });
      video.removeAttribute("src");
      video.load();
      window.removeEventListener("pagehide", stopSession);
      stopSession();
    };
  }, [videoRef, play, idx, next, startReq, forceReq, audioReq, candidates, setPhase, clearSkipNote, langRef]);

  const selectHlsAudio = (trackId: number) => {
    if (hlsRef.current) hlsRef.current.audioTrack = trackId;
    setHlsAudio((s) => ({ ...s, current: trackId }));
  };
  return { hlsAudio, selectHlsAudio };
}
