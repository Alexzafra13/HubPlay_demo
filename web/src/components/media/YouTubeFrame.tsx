import { useEffect, useRef, useState } from "react";

// El reproductor de YouTube sin nada de YouTube a la vista. Su API no deja
// quitar el título, el logo ni los botones, así que:
//  - el iframe es más alto que el vídeo: YouTube lo centra y pinta el título
//    y el logo en las franjas que sobran, que quedan recortadas;
//  - los botones del centro salen al arrancar y al parar: `clean` dice cuándo
//    lleva un rato en marcha y ya no están. Hasta entonces no se enseña.
// Se habla con él por mensajes (lo que hace su API por dentro, sin cargar su
// script).

const ORIGIN = "https://www.youtube-nocookie.com";
/** Lo que tardan en irse los botones desde que arranca. */
const CHROME_S = 3;
/** La franja que se recorta arriba y abajo. */
const CHROME_PX = 120;
const ENDED = 0;
const PLAYING = 1;
const PAUSED = 2;
const BUFFERING = 3;

export interface YouTubeStatus {
  /** Segundos; 0 si aún no se sabe. */
  duration: number;
  time: number;
  /** En marcha y sin botones encima: se puede enseñar. */
  clean: boolean;
  ended: boolean;
}

interface PlayerInfo {
  playerState?: number;
  currentTime?: number;
  duration?: number;
  progressState?: { duration?: number };
}

const SIZE = {
  // Llena el hueco y recorta lo que sobra, como object-cover.
  cover: { width: "max(100cqw, 177.78cqh)", height: "max(100cqh, 56.25cqw)" },
  // Entero dentro del hueco, como object-contain.
  contain: { width: "min(100cqw, 177.78cqh)", height: "min(100cqh, 56.25cqw)" },
};

function send(frame: HTMLIFrameElement | null, msg: object) {
  frame?.contentWindow?.postMessage(JSON.stringify(msg), ORIGIN);
}
const command = (frame: HTMLIFrameElement | null, func: string, ...args: unknown[]) =>
  send(frame, { event: "command", func, args });

export function YouTubeFrame({
  videoKey,
  fit,
  sound = false,
  onStatus,
  onError,
}: {
  videoKey: string;
  fit: keyof typeof SIZE;
  sound?: boolean;
  /** Desde que arranca. */
  onStatus: (s: YouTubeStatus) => void;
  /** Retirado, bloqueado en el país, sin permiso para incrustarlo… */
  onError: () => void;
}) {
  const frame = useRef<HTMLIFrameElement>(null);
  const answered = useRef(false);
  const [loaded, setLoaded] = useState(false);
  const [clean, setClean] = useState(false);
  const cb = useRef({ onStatus, onError });
  useEffect(() => {
    cb.current = { onStatus, onError };
  });

  useEffect(() => {
    let state = -1;
    let time = 0;
    let duration = 0;
    let since = 0; // por dónde iba al arrancar
    let started = false;
    const onMessage = (e: MessageEvent) => {
      if (e.origin !== ORIGIN || e.source !== frame.current?.contentWindow) return;
      let msg: { event?: string; info?: unknown };
      try {
        msg = JSON.parse(String(e.data)) as typeof msg;
      } catch {
        return;
      }
      answered.current = true;
      if (msg.event === "onError") return cb.current.onError();
      const info: PlayerInfo =
        msg.event === "onStateChange" ? { playerState: Number(msg.info) } : ((msg.info as PlayerInfo | null) ?? {});
      time = info.currentTime ?? time;
      duration = info.duration || info.progressState?.duration || duration;
      const next = info.playerState ?? state;
      const running = next === PLAYING || next === BUFFERING;
      if (running && state !== PLAYING && state !== BUFFERING) since = time;
      // En silencio pone subtítulos solo.
      if (next === PLAYING && state !== PLAYING) command(frame.current, "unloadModule", "captions");
      // Lo paró el sistema (otra app con sonido, bloquear el móvil): que siga.
      if (next === PAUSED && state !== PAUSED) command(frame.current, "playVideo");
      state = next;
      // Antes de arrancar puede contar cosas del vídeo, pero no por dónde va.
      if (next === PLAYING) started = true;
      if (!started) {
        time = 0;
        return;
      }
      const ok = running && time - since >= CHROME_S;
      setClean(ok);
      cb.current.onStatus({ duration, time, clean: ok, ended: state === ENDED });
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  // El reproductor no cuenta nada hasta que se le saluda, y al cargar aún
  // puede no estar escuchando: se repite hasta que contesta.
  useEffect(() => {
    if (!loaded) return;
    const id = setInterval(() => {
      if (answered.current) clearInterval(id);
      else send(frame.current, { event: "listening", id: 1, channel: "widget" });
    }, 250);
    return () => clearInterval(id);
  }, [loaded]);

  // Empieza en silencio (si no, el navegador no lo deja arrancar solo).
  useEffect(() => {
    if (clean) command(frame.current, sound ? "unMute" : "mute");
  }, [clean, sound]);

  const params = new URLSearchParams({
    autoplay: "1",
    mute: "1",
    controls: "0",
    playsinline: "1",
    rel: "0",
    iv_load_policy: "3",
    disablekb: "1",
    fs: "0",
    enablejsapi: "1",
    origin: window.location.origin,
  });
  return (
    <div
      className={`pointer-events-none absolute inset-0 overflow-hidden transition-opacity duration-700 ${clean ? "opacity-100" : "opacity-0"}`}
      style={{ containerType: "size" }}
    >
      <div className="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 overflow-hidden" style={SIZE[fit]}>
        <iframe
          ref={frame}
          src={`${ORIGIN}/embed/${encodeURIComponent(videoKey)}?${params}`}
          title=""
          aria-hidden
          tabIndex={-1}
          allow="autoplay; encrypted-media"
          referrerPolicy="strict-origin-when-cross-origin"
          onLoad={() => setLoaded(true)}
          className="absolute inset-x-0 w-full max-w-none border-0"
          style={{ top: -CHROME_PX, height: `calc(100% + ${2 * CHROME_PX}px)` }}
        />
      </div>
    </div>
  );
}
