import { useTranslation } from "react-i18next";
import { useNowTick } from "@/hooks/useNowTick";
import { clockLabel } from "./broadcast";

/** La mosca: el canal y la hora, arriba a la derecha, como en la tele
 *  (el logo de HubPlay TV irá aquí cuando esté). Encima del vídeo, no dentro (no obliga a
 *  recodificar). */
export function ChannelBug({ name }: { name: string }) {
  const { i18n } = useTranslation();
  const now = useNowTick(15_000);
  return (
    <div className="pointer-events-none absolute right-5 top-5 flex items-center gap-3 text-white/85 drop-shadow-[0_1px_6px_rgba(0,0,0,0.7)] md:right-8 md:top-7">
      <span className="flex items-center gap-1.5 text-sm font-bold tracking-wide md:text-base">
        {name}
      </span>
      <span className="text-sm font-semibold tabular-nums text-white/70 md:text-base">{clockLabel(new Date(now), i18n.language)}</span>
    </div>
  );
}
