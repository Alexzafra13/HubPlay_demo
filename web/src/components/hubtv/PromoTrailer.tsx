import { useEffect, useRef, useState } from "react";

// El tráiler de una promo, a pantalla completa. Se habla con el
// reproductor de YouTube por mensajes (lo que hace su API por dentro, sin
// cargar su script): así se enseña cuando ya se mueve y si cabe entero, se
// quita justo antes de su pantalla final y, si no se puede ver (retirado,
// bloqueado, sin red), se avisa y la promo se queda con su imagen.

const ORIGIN = "https://www.youtube-nocookie.com";
const START_MS = 8_000;
/** Sin avanzar este rato, se ha quedado colgado. */
const STALL_MS = 6_000;
/** Se quita esto antes del final: detrás va la pantalla de YouTube. */
const END_LEAD_S = 1;
const ENDED = 0;
const PLAYING = 1;

interface PlayerInfo {
  playerState?: number;
  currentTime?: number;
  duration?: number;
  progressState?: { duration?: number };
}

export function PromoTrailer({
  videoKey,
  sound,
  endsBy,
  onPlaying,
  onDone,
}: {
  videoKey: string;
  sound: boolean;
  /** Tiene que haber acabado a esta hora de este reloj (ms). */
  endsBy: number;
  onPlaying: () => void;
  /** Acabó, no cabe o no se pudo ver. */
  onDone: () => void;
}) {
  const frame = useRef<HTMLIFrameElement>(null);
  const answered = useRef(false);
  const [playing, setPlaying] = useState(false);
  const cb = useRef({ onPlaying, onDone, endsBy });
  useEffect(() => {
    cb.current = { onPlaying, onDone, endsBy };
  });

  useEffect(() => {
    let timer = setTimeout(() => finish(), START_MS);
    let over = false;
    let started = false;
    let shown = false;
    let duration = 0;
    let last = 0;
    const finish = () => {
      if (over) return;
      over = true;
      clearTimeout(timer);
      cb.current.onDone();
    };
    const onMessage = (e: MessageEvent) => {
      if (over || e.origin !== ORIGIN || e.source !== frame.current?.contentWindow) return;
      let msg: { event?: string; info?: unknown };
      try {
        msg = JSON.parse(String(e.data)) as typeof msg;
      } catch {
        return;
      }
      answered.current = true;
      if (msg.event === "onError") return finish();
      const info: PlayerInfo = msg.event === "onStateChange" ? { playerState: Number(msg.info) } : ((msg.info as PlayerInfo | null) ?? {});
      duration = info.duration || info.progressState?.duration || duration;
      if (info.playerState === ENDED) return finish();
      if (info.playerState === PLAYING) started = true;
      const at = info.currentTime ?? last;
      if (started && !shown && duration > 0) {
        // A medias no: si no llega a su final, no se empieza.
        if (Date.now() + (duration - at) * 1000 > cb.current.endsBy) return finish();
        shown = true;
        last = -1;
        setPlaying(true);
        cb.current.onPlaying();
      }
      if (!shown) return;
      if (at >= duration - END_LEAD_S) return finish();
      if (at > last) {
        last = at;
        clearTimeout(timer);
        timer = setTimeout(finish, STALL_MS);
      }
    };
    window.addEventListener("message", onMessage);
    return () => {
      over = true;
      clearTimeout(timer);
      window.removeEventListener("message", onMessage);
    };
  }, []);

  const send = (msg: object) => frame.current?.contentWindow?.postMessage(JSON.stringify(msg), ORIGIN);

  // El reproductor no cuenta nada hasta que se le saluda, y al cargar aún
  // puede no estar escuchando: se repite hasta que contesta.
  const [loaded, setLoaded] = useState(false);
  useEffect(() => {
    if (!loaded) return;
    const id = setInterval(() => {
      if (answered.current) clearInterval(id);
      else send({ event: "listening", id: 1, channel: "widget" });
    }, 250);
    return () => clearInterval(id);
  }, [loaded]);

  // Empieza en silencio (si no, el navegador no lo deja arrancar solo).
  useEffect(() => {
    if (playing) send({ event: "command", func: sound ? "unMute" : "mute", args: [] });
  }, [playing, sound]);

  const params = new URLSearchParams({
    autoplay: "1",
    mute: "1",
    controls: "0",
    playsinline: "1",
    rel: "0",
    iv_load_policy: "3",
    disablekb: "1",
    enablejsapi: "1",
    origin: window.location.origin,
  });
  return (
    <iframe
      ref={frame}
      src={`${ORIGIN}/embed/${encodeURIComponent(videoKey)}?${params}`}
      title=""
      aria-hidden
      tabIndex={-1}
      allow="autoplay; encrypted-media"
      referrerPolicy="strict-origin-when-cross-origin"
      onLoad={() => setLoaded(true)}
      className={`pointer-events-none absolute inset-0 m-auto aspect-video max-h-full w-full border-0 bg-black transition-opacity duration-700 ${playing ? "opacity-100" : "opacity-0"}`}
    />
  );
}
