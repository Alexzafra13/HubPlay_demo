import { useTranslation } from "react-i18next";
import { m } from "framer-motion";
import { LogOut, Pencil } from "lucide-react";
import type { ProfileSummary } from "@/api/types";
import { avatarColorForUser } from "@/utils/avatarColor";
import { getInitials } from "@/utils/userDisplay";
import { lighten, darken } from "./colorShift";

interface ProfileCardProps {
  profile: ProfileSummary;
  onClick: () => void;
  onHoverChange?: (hovering: boolean) => void;
  /** Compact (list-row) layout when the picker is the side rail
   *  next to the poster wall. Default false → big-tile layout. */
  compact?: boolean;
}

function ProfileCard({
  profile,
  onClick,
  onHoverChange,
  compact = false,
}: ProfileCardProps) {
  const { t } = useTranslation();
  const palette = avatarColorForUser(profile);
  const initials = getInitials({
    display_name: profile.display_name,
    username: profile.username,
  });

  // Compact (vertical-stack) variant: list row with a smaller avatar
  // on the left, the name on the right, and a subtle background that
  // brightens on hover. Reads as a sidebar list rather than a row of
  // hero tiles, which is what the user asked for ("arriba a abajo")
  // and matches HBO Max / Disney+ TV-shaped surfaces.
  if (compact) {
    return (
      <m.button
        type="button"
        onClick={onClick}
        onMouseEnter={() => onHoverChange?.(true)}
        onMouseLeave={() => onHoverChange?.(false)}
        onFocus={() => onHoverChange?.(true)}
        onBlur={() => onHoverChange?.(false)}
        variants={{
          hidden: { opacity: 0, x: -16 },
          show: { opacity: 1, x: 0 },
        }}
        transition={{ duration: 0.45, ease: [0.22, 0.61, 0.36, 1] }}
        whileHover={{ x: 4 }}
        whileTap={{ scale: 0.98 }}
        className="group relative flex w-full items-center gap-4 rounded-2xl border border-transparent bg-white/0 px-3 py-2.5 text-left transition-all duration-300 hover:border-white/10 hover:bg-white/5 focus:outline-none focus-visible:border-accent/40"
        aria-label={t("whoIsWatching.pickProfile", {
          name: profile.display_name || profile.username,
        })}
      >
        {/* Halo bleed behind the avatar in the row's palette colour.
            Smaller than the hero variant since the row's height is
            ~ 80 px, but the same recipe so the visual language stays
            consistent across both layouts. */}
        <span
          aria-hidden
          className="absolute left-2 top-1/2 -z-10 size-20 -translate-y-1/2 rounded-full opacity-0 blur-2xl transition-opacity duration-300 group-hover:opacity-70 group-focus-visible:opacity-70"
          style={{
            background: `radial-gradient(closest-side, ${palette.background}, transparent 70%)`,
          }}
        />
        <div
          className="relative flex size-16 flex-none items-center justify-center overflow-hidden rounded-full text-2xl font-extralight text-white shadow-lg ring-2 ring-transparent transition-all duration-300 group-hover:ring-white/30 group-focus-visible:ring-accent"
          style={{
            background: `linear-gradient(160deg, ${lighten(palette.background, 0.12)}, ${palette.background} 45%, ${darken(palette.background, 0.18)})`,
          }}
        >
          <span
            aria-hidden
            className="pointer-events-none absolute inset-0 bg-gradient-to-b from-white/10 via-transparent to-transparent"
          />
          <span className="relative">{initials}</span>
          {profile.has_pin && (
            <span
              className="absolute bottom-0 right-0 flex size-5 items-center justify-center rounded-full bg-black/70 text-white shadow-md backdrop-blur-sm"
              aria-hidden
            >
              <svg
                className="size-2.5"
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
        <div className="min-w-0 flex-1">
          <p className="truncate text-base font-light tracking-wide text-text-primary">
            {profile.display_name || profile.username.split("/").pop()}
          </p>
          {profile.has_pin && (
            <p className="text-xs text-text-muted">
              {t("whoIsWatching.pinRequiredHint", {
                defaultValue: "Pedirá PIN",
              })}
            </p>
          )}
        </div>
      </m.button>
    );
  }

  // Hero-tile variant — used when the picker is centred (no
  // poster wall). Big circular avatar with name underneath.
  return (
    <m.button
      type="button"
      onClick={onClick}
      onMouseEnter={() => onHoverChange?.(true)}
      onMouseLeave={() => onHoverChange?.(false)}
      onFocus={() => onHoverChange?.(true)}
      onBlur={() => onHoverChange?.(false)}
      variants={{
        hidden: { opacity: 0, y: 16 },
        show: { opacity: 1, y: 0 },
      }}
      transition={{ duration: 0.45, ease: [0.22, 0.61, 0.36, 1] }}
      whileHover={{ scale: 1.06, y: -4 }}
      whileTap={{ scale: 0.97 }}
      className="group relative flex flex-col items-center gap-4 focus:outline-none"
      aria-label={t("whoIsWatching.pickProfile", {
        name: profile.display_name || profile.username,
      })}
    >
      <span
        aria-hidden
        className="absolute -inset-6 rounded-full opacity-0 blur-2xl transition-opacity duration-300 group-hover:opacity-70 group-focus-visible:opacity-70"
        style={{
          background: `radial-gradient(closest-side, ${palette.background}, transparent 70%)`,
        }}
      />

      <div
        className="relative flex size-36 items-center justify-center overflow-hidden rounded-full text-5xl font-extralight tracking-tight text-white shadow-2xl ring-2 ring-transparent transition-all duration-300 group-hover:ring-white/30 group-focus-visible:ring-accent group-focus-visible:ring-offset-4 group-focus-visible:ring-offset-transparent sm:h-40 sm:w-40 sm:text-6xl"
        style={{
          background: `linear-gradient(160deg, ${lighten(palette.background, 0.12)}, ${palette.background} 45%, ${darken(palette.background, 0.18)})`,
        }}
      >
        <span
          aria-hidden
          className="pointer-events-none absolute inset-0 bg-gradient-to-b from-white/10 via-transparent to-transparent"
        />
        <span className="relative">{initials}</span>
        {profile.has_pin && (
          <span
            className="absolute bottom-2.5 right-2.5 flex size-7 items-center justify-center rounded-full bg-black/70 text-white shadow-md backdrop-blur-sm"
            aria-hidden
          >
            <svg
              className="size-3.5"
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
      <span className="relative max-w-[10rem] truncate text-base font-light tracking-wide text-text-secondary transition-colors group-hover:text-text-primary">
        {profile.display_name || profile.username.split("/").pop()}
      </span>
    </m.button>
  );
}

// ProfilePicker — encabezado + grid de tarjetas de perfil + acciones
// secundarias (gestionar / cerrar sesión). Extraído del closure inline
// que vivía en WhoIsWatching para que React pueda diff-arlo bien y
// para satisfacer la regla `react-doctor/no-render-in-render` (el
// closure inline rompe la reconciliación en cada render del padre).
interface ProfilePickerProps {
  alignment: "center" | "start";
  profiles: ProfileSummary[] | undefined;
  canManage: boolean;
  onPickProfile: (p: ProfileSummary) => void | Promise<void>;
  onHoverProfile: (id: string | null) => void;
  onSignOut: () => void | Promise<void>;
  onManageProfiles: () => void;
}

export function ProfilePicker({
  alignment,
  profiles,
  canManage,
  onPickProfile,
  onHoverProfile,
  onSignOut,
  onManageProfiles,
}: ProfilePickerProps) {
  const { t } = useTranslation();
  return (
    <div
      className={[
        "flex flex-col",
        alignment === "center" ? "items-center text-center" : "items-start text-left",
      ].join(" ")}
    >
      <m.h1
        initial={{ opacity: 0, y: -6 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.4, ease: [0.22, 0.61, 0.36, 1] }}
        className="mb-3 text-5xl font-extralight tracking-[-0.015em] text-text-primary sm:text-6xl"
      >
        {t("whoIsWatching.title")}
      </m.h1>
      <m.p
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        transition={{ duration: 0.5, delay: 0.15 }}
        className="mb-12 text-sm tracking-wider text-text-muted"
      >
        {t("whoIsWatching.subtitle", {
          defaultValue: "Selecciona tu perfil para continuar.",
        })}
      </m.p>
      <m.div
        initial="hidden"
        animate="show"
        variants={{
          hidden: {},
          show: {
            transition: { staggerChildren: 0.08, delayChildren: 0.2 },
          },
        }}
        className={[
          // En el split-layout (alignment="start") el picker es una
          // columna vertical al lado del wall — patrón HBO/Disney+ en
          // TV. La fila centrada cubre la forma de escritorio Netflix.
          alignment === "start"
            ? "flex flex-col gap-6"
            : "flex flex-wrap justify-center gap-8 sm:gap-10",
        ].join(" ")}
      >
        {profiles?.map((p) => (
          <ProfileCard
            key={p.id}
            profile={p}
            onClick={() => void onPickProfile(p)}
            onHoverChange={(h) => onHoverProfile(h ? p.id : null)}
            compact={alignment === "start"}
          />
        ))}
      </m.div>

      <m.div
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        transition={{ duration: 0.5, delay: 0.5 }}
        className={[
          "mt-12 flex flex-wrap items-center gap-3 text-xs",
          alignment === "center" ? "justify-center" : "justify-start",
        ].join(" ")}
      >
        {canManage && (
          <button
            type="button"
            onClick={onManageProfiles}
            className="inline-flex items-center gap-1.5 rounded-full border border-white/10 bg-white/5 px-4 py-2 text-text-secondary backdrop-blur-md transition-all hover:border-white/20 hover:bg-white/10 hover:text-text-primary"
          >
            <Pencil className="size-3.5" />
            {t("whoIsWatching.manageProfiles", {
              defaultValue: "Gestionar perfiles",
            })}
          </button>
        )}
        <button
          type="button"
          onClick={() => void onSignOut()}
          className="inline-flex items-center gap-1.5 rounded-full border border-red-500/20 bg-red-500/5 px-4 py-2 text-red-400/85 backdrop-blur-md transition-all hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-400"
        >
          <LogOut className="size-3.5" />
          {t("whoIsWatching.signOut", {
            defaultValue: "Cerrar sesión",
          })}
        </button>
      </m.div>
    </div>
  );
}
