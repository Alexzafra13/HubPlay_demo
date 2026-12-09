import { useState } from "react";
import type { ProfileSummary } from "@/api/types";
import { avatarColorForUser } from "@/utils/avatarColor";
import { getInitials } from "@/utils/userDisplay";

const SIZES = {
  sm: {
    circle: "size-16 text-2xl",
    lock: "size-5 -bottom-0.5 -right-0.5",
    lockIcon: "size-2.5",
  },
  md: { circle: "size-28 text-3xl", lock: "", lockIcon: "" },
  lg: {
    circle: "size-36 text-5xl tracking-tight sm:size-40 sm:text-6xl",
    lock: "size-8 bottom-1 right-1 sm:bottom-2 sm:right-2",
    lockIcon: "size-3.5",
  },
};

interface Props {
  profile: ProfileSummary;
  size: keyof typeof SIZES;
  /** Candado si el perfil tiene PIN. */
  showLock?: boolean;
  className?: string;
}

/** Círculo del perfil: su foto o sus iniciales sobre un degradado de su color. */
export function ProfileAvatar({
  profile,
  size,
  showLock = false,
  className = "",
}: Props) {
  const s = SIZES[size];
  const base = avatarColorForUser(profile).background;
  // Si la foto falla (borrada, 404) se vuelve a las iniciales.
  const [failedSrc, setFailedSrc] = useState<string | null>(null);
  const photo =
    profile.avatar_image_url && profile.avatar_image_url !== failedSrc
      ? profile.avatar_image_url
      : null;

  return (
    // El candado va fuera del círculo: dentro, overflow-hidden lo recortaba.
    <div className="relative flex-none">
      <div
        className={`relative flex items-center justify-center overflow-hidden rounded-full font-extralight text-white ${s.circle} ${className}`}
        // Un poco más claro arriba y más oscuro abajo: parece iluminado sin cambiar de color.
        style={{
          background: `linear-gradient(160deg, ${shade(base, 0.12)}, ${base} 45%, ${shade(base, -0.18)})`,
        }}
      >
        {photo ? (
          <img
            src={photo}
            alt=""
            className="size-full object-cover"
            onError={() => setFailedSrc(photo)}
          />
        ) : (
          <>
            <span
              aria-hidden
              className="pointer-events-none absolute inset-0 bg-gradient-to-b from-white/10 via-transparent to-transparent"
            />
            <span className="relative">{getInitials(profile)}</span>
          </>
        )}
      </div>
      {showLock && profile.has_pin && (
        <span
          aria-hidden
          className={`absolute flex items-center justify-center rounded-full bg-black/75 text-white shadow-md ring-2 ring-bg-base backdrop-blur-sm ${s.lock}`}
        >
          <svg
            className={s.lockIcon}
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth={2}
          >
            <rect x="5" y="11" width="14" height="9" rx="2" />
            <path d="M8 11V7a4 4 0 0 1 8 0v4" />
          </svg>
        </span>
      )}
    </div>
  );
}

function shade(hex: string, amount: number): string {
  const m = /^#?([a-f\d]{2})([a-f\d]{2})([a-f\d]{2})$/i.exec(hex);
  if (!m) return hex;
  const c = (h: string) =>
    Math.max(0, Math.min(255, parseInt(h, 16) + Math.round(255 * amount)));
  return `rgb(${c(m[1])}, ${c(m[2])}, ${c(m[3])})`;
}
