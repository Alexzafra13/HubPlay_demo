import { useEffect, useRef, useState } from "react";

// El tráiler de una promo, a pantalla completa. Se habla con el
// reproductor de YouTube por mensajes (lo que hace su API por dentro, sin
// cargar su script): así se enseña cuando ya se mueve, se sabe cuándo
// acaba y, si no se puede ver (retirado, bloqueado, sin red), se avisa y
// la promo se queda con su imagen.

const ORIGIN = "https://www.youtube-nocookie.com";
const START_MS = 8_000;
// Un tráiler largo se corta: es un anuncio.
const MAX_MS = 180_000;
const ENDED = 0;
const PLAYING = 1;

export function PromoTrailer({
  videoKey,
  sound,
  onPlaying,
  onDone,
}: {
  videoKey: string;
  sound: boolean;
  onPlaying: () => void;
  /** Acabó o no se pudo ver. */
  onDone: () => void;
}) {
  const frame = useRef<HTMLIFrameElement>(null);
  const answered = useRef(false);
  const [playing, setPlaying] = useState(false);
  const cb = useRef({ onPlaying, onDone });
  useEffect(() => {
    cb.current = { onPlaying, onDone };
  });

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (e.origin !== ORIGIN || e.source !== frame.current?.contentWindow) return;
      let msg: { event?: string; info?: unknown };
      try {
        msg = JSON.parse(String(e.data)) as typeof msg;
      } catch {
        return;
      }
      answered.current = true;
      if (msg.event === "onError") return cb.current.onDone();
      const info = msg.info;
      const state = msg.event === "onStateChange" ? info : (info as { playerState?: number } | null)?.playerState;
      if (state === PLAYING) {
        setPlaying(true);
        cb.current.onPlaying();
      }
      if (state === ENDED) cb.current.onDone();
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  // Si no arranca a tiempo, o se alarga, fuera.
  useEffect(() => {
    const id = setTimeout(() => cb.current.onDone(), playing ? MAX_MS : START_MS);
    return () => clearTimeout(id);
  }, [playing]);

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
