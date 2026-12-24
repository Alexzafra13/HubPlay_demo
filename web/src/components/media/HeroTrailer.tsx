import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { shouldSkipTrailer, TRAILER_DISMISSED_KEY } from "@/utils/trailers";
import { YouTubeFrame, type YouTubeStatus } from "./YouTubeFrame";

export interface HeroTrailerProps {
  siteKey: string;
  videoKey: string;
  /** Tráileres apagados en Ajustes: no se pinta nada. */
  userOptedOut?: boolean;
  /** Ya se ve: el padre desvanece la imagen de fondo. */
  onReveal?: () => void;
  /** Se quitó, acabó o se paró: vuelve la imagen. */
  onDismiss?: () => void;
}

/** La portada se ve un momento antes de empezar a cargar nada. */
const LOAD_MS = 2_500;
/** Si en este rato no se ve (red, bloqueador, móvil en ahorro de batería que
 *  no deja arrancar vídeos solos), se deja la imagen. */
const START_MS = 12_000;
/** Se quita esto antes del final: detrás va la pantalla de YouTube. */
const END_LEAD_S = 1.5;

/**
 * El tráiler en silencio de la portada de una ficha, en el sitio de la imagen
 * de fondo y con su mismo recorte. Es un adorno: ante la duda se queda la
 * imagen, y un clic nunca llega al reproductor.
 */
export function HeroTrailer(props: HeroTrailerProps) {
  // Se decide una vez, al montar.
  const [skipped] = useState(() => shouldSkipTrailer(props.userOptedOut ?? false));
  const [gone, setGone] = useState(false);
  if (skipped || gone || (props.siteKey !== "YouTube" && props.siteKey !== "Vimeo")) return null;
  return (
    <ActiveTrailer
      {...props}
      onGone={() => {
        setGone(true);
        props.onDismiss?.();
      }}
    />
  );
}

function ActiveTrailer({ siteKey, videoKey, onReveal, onDismiss, onGone }: HeroTrailerProps & { onGone: () => void }) {
  const { t } = useTranslation();
  const wrapper = useRef<HTMLDivElement>(null);
  const [seen, setSeen] = useState(() => typeof IntersectionObserver === "undefined");
  const [loaded, setLoaded] = useState(false);
  const [revealed, setRevealed] = useState(false);
  const gone = useRef(onGone);
  useEffect(() => {
    gone.current = onGone;
  });

  // No se pide nada a YouTube si la portada no llega a verse.
  useEffect(() => {
    if (seen || !wrapper.current) return;
    const observer = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && setSeen(true), {
      threshold: 0.25,
    });
    observer.observe(wrapper.current);
    return () => observer.disconnect();
  }, [seen]);

  // Antes se pregunta si se puede incrustar: si no, saldría el error de
  // YouTube en la portada.
  useEffect(() => {
    if (!seen) return;
    const ctl = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const at = Date.now();
    void canEmbed(siteKey, videoKey, ctl.signal).then((ok) => {
      if (ctl.signal.aborted) return;
      if (!ok) return gone.current();
      timer = setTimeout(() => setLoaded(true), Math.max(0, LOAD_MS - (Date.now() - at)));
    });
    return () => {
      ctl.abort();
      clearTimeout(timer);
    };
  }, [seen, siteKey, videoKey]);

  // También si se para a mitad y no vuelve.
  useEffect(() => {
    if (!loaded || revealed) return;
    const id = setTimeout(() => gone.current(), START_MS);
    return () => clearTimeout(id);
  }, [loaded, revealed]);

  const show = (on: boolean) => {
    if (on === revealed) return;
    setRevealed(on);
    (on ? onReveal : onDismiss)?.();
  };
  const onStatus = ({ time, duration, clean, ended }: YouTubeStatus) => {
    if (ended || (duration > 0 && time >= duration - END_LEAD_S)) onGone();
    else show(clean);
  };

  const skip = () => {
    try {
      sessionStorage.setItem(TRAILER_DISMISSED_KEY, "1");
    } catch {
      // Sin almacenamiento vale para esta ficha.
    }
    onGone();
  };

  return (
    <div ref={wrapper} className="absolute inset-0">
      {loaded && (
        <div
          className={`hero-backdrop-box pointer-events-none transition-opacity duration-700 ${revealed ? "opacity-100" : "opacity-0"}`}
        >
          {siteKey === "Vimeo" ? (
            <VimeoFrame videoKey={videoKey} onReady={() => show(true)} />
          ) : (
            <YouTubeFrame videoKey={videoKey} fit="cover" onStatus={onStatus} onError={onGone} />
          )}
        </div>
      )}

      {/* En móvil arriba, bajo la barra: al pie de la franja tapaba el
          título. */}
      {revealed && (
        <button
          type="button"
          onClick={skip}
          className="absolute right-4 top-[calc(var(--topbar-height)_+_0.75rem)] z-20 flex h-9 cursor-pointer items-center gap-1.5 rounded-full bg-black/60 px-3 text-xs font-medium text-white backdrop-blur-sm transition-colors hover:bg-black/80 md:bottom-4 md:top-auto"
        >
          <svg className="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} aria-hidden>
            <path strokeLinecap="round" strokeLinejoin="round" d="M6 18L18 6M6 6l12 12" />
          </svg>
          {t("itemDetail.dismissTrailer")}
        </button>
      )}
    </div>
  );
}

/** Vimeo sí tiene un modo sin nada encima (background=1). */
function VimeoFrame({ videoKey, onReady }: { videoKey: string; onReady: () => void }) {
  const [up, setUp] = useState(false);
  const ready = useRef(onReady);
  useEffect(() => {
    ready.current = onReady;
  });
  useEffect(() => {
    if (!up) return;
    const id = setTimeout(() => ready.current(), 1_200);
    return () => clearTimeout(id);
  }, [up]);
  return (
    <iframe
      src={`https://player.vimeo.com/video/${encodeURIComponent(videoKey)}?background=1&autoplay=1&muted=1&loop=1`}
      title=""
      aria-hidden
      tabIndex={-1}
      allow="autoplay; encrypted-media"
      referrerPolicy="strict-origin-when-cross-origin"
      onLoad={() => setUp(true)}
      className="absolute inset-0 size-full border-0"
    />
  );
}

/** oEmbed responde 401 si no se puede incrustar o no se ve en el país, y 404
 *  si se retiró. */
async function canEmbed(site: string, key: string, signal: AbortSignal): Promise<boolean> {
  const url =
    site === "Vimeo"
      ? `https://vimeo.com/api/oembed.json?url=${encodeURIComponent(`https://vimeo.com/${key}`)}`
      : `https://www.youtube.com/oembed?url=${encodeURIComponent(`https://youtu.be/${key}`)}&format=json`;
  try {
    return (await fetch(url, { signal })).ok;
  } catch {
    return false;
  }
}
