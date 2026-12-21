import type { HubTVSlot } from "@/api/types";

/** El logo de la película o la serie (como en la portada de la ficha);
 *  si no tiene, su título en grande. */
export function TitleMark({ slot, size = "md" }: { slot: HubTVSlot; size?: "md" | "lg" }) {
  const h = size === "lg" ? "max-h-28 md:max-h-36" : "max-h-14 md:max-h-20";
  if (slot.logo_url) {
    return <img src={slot.logo_url} alt={slot.title ?? ""} className={`${h} w-auto max-w-[70vw] object-contain object-left drop-shadow-lg md:max-w-md`} />;
  }
  return (
    <p className={`font-bold leading-tight text-white drop-shadow-lg ${size === "lg" ? "text-4xl md:text-6xl" : "text-2xl md:text-3xl"}`}>
      {slot.title}
    </p>
  );
}
