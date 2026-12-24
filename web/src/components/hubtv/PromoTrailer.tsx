import { useEffect, useRef } from "react";
import { YouTubeFrame, type YouTubeStatus } from "@/components/media/YouTubeFrame";

// El tráiler de una promo, a pantalla completa: se enseña cuando ya se mueve
// y si cabe entero, se quita justo antes de la pantalla final de YouTube y,
// si no se puede ver (retirado, bloqueado, sin red), se avisa y la promo se
// queda con su imagen.

const START_MS = 8_000;
/** Sin avanzar este rato, se ha quedado colgado. */
const STALL_MS = 6_000;
/** Se quita esto antes del final: detrás va la pantalla de YouTube. */
const END_LEAD_S = 1;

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
  const run = useRef({ over: false, shown: false, last: 0, timer: undefined as ReturnType<typeof setTimeout> | undefined });
  const done = useRef(onDone);
  useEffect(() => {
    done.current = onDone;
  });

  const finish = () => {
    if (run.current.over) return;
    run.current.over = true;
    clearTimeout(run.current.timer);
    done.current();
  };
  const watch = (ms: number) => {
    clearTimeout(run.current.timer);
    run.current.timer = setTimeout(finish, ms);
  };
  useEffect(() => {
    const r = run.current;
    r.over = false;
    watch(START_MS);
    return () => {
      r.over = true;
      clearTimeout(r.timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- solo al montar
  }, []);

  const onStatus = ({ time, duration, clean, ended }: YouTubeStatus) => {
    const r = run.current;
    if (r.over) return;
    if (ended) return finish();
    if (time > r.last) {
      r.last = time;
      watch(STALL_MS);
    }
    if (!duration) return;
    // A medias no: si no llega a su final, no se empieza.
    if (!r.shown && time > 0 && Date.now() + (duration - time) * 1000 > endsBy) return finish();
    if (clean && !r.shown) {
      r.shown = true;
      onPlaying();
    }
    if (time >= duration - END_LEAD_S) finish();
  };

  return <YouTubeFrame videoKey={videoKey} fit="contain" sound={sound} onStatus={onStatus} onError={finish} />;
}
