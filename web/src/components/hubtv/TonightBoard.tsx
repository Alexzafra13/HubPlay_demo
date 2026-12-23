import { useEffect, useEffectEvent } from "react";
import { useTranslation } from "react-i18next";
import type { HubTVSlot } from "@/api/types";
import { clockLabel } from "./broadcast";
import { TitleMark } from "./TitleMark";

/** Lo que se queda el cartel: da para leer tres títulos con calma. */
const BOARD_MS = 14_000;

/** "Esta noche en HubPlay Cine": las películas que vienen, cada una en su
 *  franja de pantalla (en columnas, o apiladas en el móvil en vertical). */
export function TonightBoard({ slots, tonight, channelName, onDone }: {
  slots: HubTVSlot[];
  tonight: boolean;
  channelName: string;
  onDone: () => void;
}) {
  const { t, i18n } = useTranslation();
  const done = useEffectEvent(onDone);
  useEffect(() => {
    const id = setTimeout(() => done(), BOARD_MS);
    return () => clearTimeout(id);
  }, []);
  return (
    <div className="absolute inset-0 flex flex-col bg-black">
      <p className="absolute inset-x-0 top-0 z-10 animate-[fade-in_0.6s_ease-out_both] bg-gradient-to-b from-black/85 to-transparent px-4 pb-10 pt-12 text-xl font-bold text-white big:px-8 big:pt-20 big:text-4xl">
        {t(tonight ? "hubtv.tonightOn" : "hubtv.nextOn", { name: channelName })}
      </p>
      <ol className="grid min-h-0 flex-1 auto-rows-fr gap-0.5 landscape:auto-cols-fr landscape:grid-flow-col">
        {slots.map((s, i) => (
          <li
            key={s.start}
            className="relative min-h-0 overflow-hidden motion-safe:animate-[hubtv-panel_0.9s_cubic-bezier(0.2,0.8,0.2,1)_both]"
            style={{ animationDelay: `${0.15 + i * 0.2}s` }}
          >
            {(s.backdrop_url ?? s.poster_url) && (
              <img
                src={s.backdrop_url ?? s.poster_url}
                alt=""
                className="absolute inset-0 size-full animate-[hubtv-kenburns_30s_ease-in-out_infinite_alternate] object-cover motion-reduce:animate-none"
              />
            )}
            <div className="absolute inset-0 bg-gradient-to-t from-black/90 via-black/30 to-black/10" />
            <div className="absolute inset-x-0 bottom-0 flex flex-col items-start gap-1.5 p-4 big:gap-3 big:p-8">
              {s.session && (
                <span className="text-[10px] font-bold uppercase tracking-[0.18em] text-white/80 big:text-xs">{t(`hubtv.session.${s.session}`)}</span>
              )}
              <TitleMark slot={s} size="panel" />
              <span className="text-2xl font-bold leading-none tabular-nums text-white drop-shadow-lg big:text-5xl">{clockLabel(s.start, i18n.language)}</span>
            </div>
          </li>
        ))}
      </ol>
    </div>
  );
}
