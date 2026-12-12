import { useState } from "react";
import { hasLogoFailed, markLogoFailed } from "./logoFailureCache";
import { cachedLogoInfo, readLogoInfo, type LogoInfo } from "./logoInfo";

/**
 * ChannelLogo renders a channel's upstream logo with a deterministic
 * initial-letter fallback when the image is missing, broken, or slow to
 * load. The fallback values (initials, bg, fg) are computed server-side
 * in `iptv.DeriveLogoFallback` so the same channel always looks the same
 * — across renders, sessions, and clients.
 *
 * Sizing is driven from the outside via `className` so parents control
 * their layout. The component only guarantees it fills the box, centers
 * the fallback text, and falls back on error.
 */
interface ChannelLogoProps {
  logoUrl?: string | null;
  initials: string;
  bg: string;
  fg: string;
  name: string;
  /** Tailwind classes for outer sizing + optional rounding, e.g. "size-10 rounded-lg". */
  className?: string;
  /** Font sizing for the initials text, e.g. "text-sm font-bold". */
  textClassName?: string;
  /** Avisa al cargar (info del logo) o al fallar (null). */
  onLogo?: (info: LogoInfo | null) => void;
}

export function ChannelLogo({
  logoUrl,
  initials,
  bg,
  fg,
  name,
  className = "size-10 rounded-lg",
  textClassName = "text-xs font-bold",
  onLogo,
}: ChannelLogoProps) {
  // Seed from the shared failure cache so a logo that already 404'd in
  // another instance never re-mounts an <img> here — straight to the
  // initials fallback, no speculative request.
  const [failed, setFailed] = useState(() => hasLogoFailed(logoUrl));
  const showImage = !!logoUrl && !failed;
  const [info, setInfo] = useState(() => cachedLogoInfo(logoUrl));

  // The background + initials always render — the <img> layers on top when
  // available. On error the image hides itself and the fallback is already
  // painted, so there's no flash / layout shift.
  return (
    <div
      className={`relative flex items-center justify-center overflow-hidden ${className}`}
      // Con el logo cargado no asoma el color de las iniciales: era un
      // marco de otro color alrededor del logo.
      style={info && showImage ? { backgroundColor: "#1b2129" } : { backgroundColor: bg, color: fg }}
      aria-label={name}
    >
      {!(info && showImage) && (
        <span className={textClassName} aria-hidden={showImage}>
          {initials}
        </span>
      )}
      {showImage && (
        <img
          src={logoUrl}
          alt=""
          // Un logo cuadrado ya trae su fondo: llena el hueco. El resto se encaja.
          className={`absolute inset-0 size-full ${info?.square ? "object-cover" : "object-contain p-1.5"}`}
          loading="lazy"
          onLoad={(e) => {
            const next = readLogoInfo(logoUrl, e.currentTarget);
            setInfo(next);
            onLogo?.(next);
          }}
          onError={() => {
            markLogoFailed(logoUrl);
            setFailed(true);
            onLogo?.(null);
          }}
        />
      )}
    </div>
  );
}
