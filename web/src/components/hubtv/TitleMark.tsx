import type { HubTVSlot } from "@/api/types";

/** El logo de la película o la serie (como en la portada de la ficha);
 *  si no tiene, su título en grande. */
export function TitleMark({ slot, size = "lg" }: { slot: Pick<HubTVSlot, "title" | "logo_url">; size?: "sm" | "lg" }) {
  if (slot.logo_url) {
    return <img src={slot.logo_url} alt={slot.title ?? ""} className={`w-auto object-contain drop-shadow-lg ${size === "lg" ? "max-h-20 max-w-[70vw] object-left big:max-h-36 big:max-w-md" : "max-h-9 max-w-[38vw] object-right big:max-h-16 big:max-w-64"}`} />;
  }
  return (
    <p className={`font-bold leading-tight text-white drop-shadow-lg ${size === "lg" ? "text-3xl big:text-6xl" : "text-base big:text-2xl"}`}>
      {slot.title}
    </p>
  );
}
