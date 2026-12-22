import { useCallback, useEffect, useRef } from "react";

/** La sintonía de HubPlay TV: entera (8,9 s) para presentar una cita
 *  ("Cine de noche"), o un corte (3,2 s) entre programas. */
const TUNES = { full: "/hubtv/ident.mp3", short: "/hubtv/ident-short.mp3" };

/** Lo que dura la entera: empieza esto antes de la hora en punto. */
export const FULL_TUNE_MS = 9_000;

export function useIdentMusic(muted: boolean): (tune: keyof typeof TUNES) => void {
  const playing = useRef<HTMLAudioElement | null>(null);
  const play = useCallback((tune: keyof typeof TUNES) => {
    playing.current?.pause();
    const audio = new Audio(TUNES[tune]);
    playing.current = audio;
    // Si el navegador no deja sonar, la cortinilla va sin música.
    void audio.play().catch(() => {});
  }, []);
  // Silenciar el canal o salir de él la corta.
  useEffect(() => {
    if (muted) playing.current?.pause();
  }, [muted]);
  useEffect(() => () => playing.current?.pause(), []);
  return useCallback((tune) => {
    if (!muted) play(tune);
  }, [muted, play]);
}
