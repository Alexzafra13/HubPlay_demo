import { HubTVLogo } from "./HubTVLogo";

/** La mosca: el logo de HubPlay TV arriba a la derecha, como en la tele.
 *  Encima del vídeo, no dentro (no obliga a recodificar). */
export function ChannelBug() {
  return (
    <div className="pointer-events-none absolute right-5 top-5 opacity-80 drop-shadow-[0_1px_6px_rgba(0,0,0,0.7)] md:right-8 md:top-7">
      <HubTVLogo height={26} />
    </div>
  );
}
