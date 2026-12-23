import { HubTVLogo } from "./HubTVLogo";

/** La mosca: el logo de HubPlay TV arriba a la izquierda, como en la tele.
 *  Encima del vídeo, no dentro (no obliga a recodificar). */
export function ChannelBug() {
  return (
    <div className="pointer-events-none absolute left-4 top-4 opacity-80 drop-shadow-[0_1px_6px_rgba(0,0,0,0.7)] big:left-8 big:top-7">
      <HubTVLogo className="h-[18px] big:h-7" />
    </div>
  );
}
