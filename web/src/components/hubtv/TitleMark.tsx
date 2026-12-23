import type { HubTVSlot } from "@/api/types";

const SIZES = {
  /** El aviso de la esquina, encima del vídeo. */
  sm: { img: "max-h-9 max-w-[38vw] object-right big:max-h-16 big:max-w-64", text: "text-base big:text-2xl" },
  /** Una de las franjas del cartel. */
  panel: { img: "max-h-10 max-w-[70%] object-left big:max-h-20", text: "text-lg big:text-3xl" },
  /** Una promo a pantalla completa. */
  lg: { img: "max-h-20 max-w-[70vw] object-left big:max-h-36 big:max-w-md", text: "text-3xl big:text-6xl" },
};

/** El logo de la película o la serie (como en la portada de la ficha);
 *  si no tiene, su título en grande. */
export function TitleMark({ slot, size = "lg" }: { slot: Pick<HubTVSlot, "title" | "logo_url">; size?: keyof typeof SIZES }) {
  if (slot.logo_url) {
    return <img src={slot.logo_url} alt={slot.title ?? ""} className={`w-auto object-contain drop-shadow-lg ${SIZES[size].img}`} />;
  }
  return <p className={`font-bold leading-tight text-white drop-shadow-lg ${SIZES[size].text}`}>{slot.title}</p>;
}
