import { useState } from "react";
import type { AdminActivityItem } from "@/api/types";
import { cachedLogoInfo, logoBackground, readLogoInfo } from "@/components/livetv/logoInfo";
import { thumb } from "@/utils/imageUrl";

/** La carátula de algo visto, llenando su hueco. El logo de un canal va
 *  entero, sobre su propio color. */
export function ItemArt({ item, width, className = "" }: { item: AdminActivityItem; width: number; className?: string }) {
  const src = thumb(item.poster_url, width);
  const channel = item.type === "channel";
  const [logo, setLogo] = useState(() => (channel ? cachedLogoInfo(src) : undefined));
  if (!src) return null;
  return (
    <span
      className={`absolute inset-0 bg-bg-elevated ${className}`}
      style={logo && { background: logoBackground(logo, null) }}
    >
      <img
        src={src}
        alt=""
        loading="lazy"
        onLoad={channel ? (e) => setLogo(readLogoInfo(src, e.currentTarget)) : undefined}
        className={`size-full ${channel ? "object-contain" : "object-cover"}`}
      />
    </span>
  );
}
