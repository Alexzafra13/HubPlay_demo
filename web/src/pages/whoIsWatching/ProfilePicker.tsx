import type { ReactNode } from "react";
import { m } from "framer-motion";
import { LogOut, Pencil } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { ProfileSummary } from "@/api/types";
import { avatarColorForUser } from "@/utils/avatarColor";
import { profileName } from "@/utils/userDisplay";
import { ProfileAvatar } from "./ProfileAvatar";

const EASE = [0.22, 0.61, 0.36, 1] as const;

interface ProfilePickerProps {
  /** "start": columna junto a los pósters; "center": fila centrada. */
  alignment: "center" | "start";
  profiles: ProfileSummary[];
  canManage: boolean;
  onPickProfile: (p: ProfileSummary) => void;
  onHoverProfile: (id: string | null) => void;
  onSignOut: () => void;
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
  const column = alignment === "start";
  return (
    <div className={`flex flex-col ${column ? "items-start text-left" : "items-center text-center"}`}>
      <m.h1
        initial={{ opacity: 0, y: -6 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.4, ease: EASE }}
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
        {t("whoIsWatching.subtitle", { defaultValue: "Selecciona tu perfil para continuar." })}
      </m.p>
      <m.div
        initial="hidden"
        animate="show"
        variants={{ hidden: {}, show: { transition: { staggerChildren: 0.08, delayChildren: 0.2 } } }}
        className={column ? "flex flex-col gap-6" : "flex flex-wrap justify-center gap-8 sm:gap-10"}
      >
        {profiles.map((p) => (
          <ProfileCard
            key={p.id}
            profile={p}
            compact={column}
            onClick={() => onPickProfile(p)}
            onHoverChange={(h) => onHoverProfile(h ? p.id : null)}
          />
        ))}
      </m.div>

      <m.div
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        transition={{ duration: 0.5, delay: 0.5 }}
        className={`mt-12 flex flex-wrap items-center gap-3 text-xs ${column ? "justify-start" : "justify-center"}`}
      >
        {canManage && (
          <PillButton onClick={onManageProfiles}>
            <Pencil className="size-3.5" />
            {t("whoIsWatching.manageProfiles", { defaultValue: "Gestionar perfiles" })}
          </PillButton>
        )}
        <SignOutButton onClick={onSignOut} />
      </m.div>
    </div>
  );
}

export function PillButton({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="inline-flex items-center gap-1.5 rounded-full border border-white/10 bg-white/5 px-4 py-2 text-xs text-text-secondary backdrop-blur-md transition-all hover:border-white/20 hover:bg-white/10 hover:text-text-primary"
    >
      {children}
    </button>
  );
}

export function SignOutButton({ onClick }: { onClick: () => void }) {
  const { t } = useTranslation();
  return (
    <button
      type="button"
      onClick={onClick}
      className="inline-flex items-center gap-1.5 rounded-full border border-red-500/20 bg-red-500/5 px-4 py-2 text-xs text-red-400/85 backdrop-blur-md transition-all hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-400"
    >
      <LogOut className="size-3.5" />
      {t("whoIsWatching.signOut", { defaultValue: "Cerrar sesión" })}
    </button>
  );
}

interface ProfileCardProps {
  profile: ProfileSummary;
  /** Fila de lista (junto a los pósters) en vez de tarjeta grande. */
  compact: boolean;
  onClick: () => void;
  onHoverChange: (hovering: boolean) => void;
}

function ProfileCard({ profile, compact, onClick, onHoverChange }: ProfileCardProps) {
  const { t } = useTranslation();
  const name = profileName(profile);
  // Halo del color del perfil detrás del avatar al pasar por encima.
  const halo = (
    <span
      aria-hidden
      className={`absolute rounded-full opacity-0 blur-2xl transition-opacity duration-300 group-hover:opacity-70 group-focus-visible:opacity-70 ${
        compact ? "left-2 top-1/2 -z-10 size-20 -translate-y-1/2" : "-inset-6"
      }`}
      style={{ background: `radial-gradient(closest-side, ${avatarColorForUser(profile).background}, transparent 70%)` }}
    />
  );

  const common = {
    type: "button" as const,
    onClick,
    onMouseEnter: () => onHoverChange(true),
    onMouseLeave: () => onHoverChange(false),
    onFocus: () => onHoverChange(true),
    onBlur: () => onHoverChange(false),
    transition: { duration: 0.45, ease: EASE },
    "aria-label": t("whoIsWatching.pickProfile", { name: profile.display_name || profile.username }),
  };

  if (compact) {
    return (
      <m.button
        {...common}
        variants={{ hidden: { opacity: 0, x: -16 }, show: { opacity: 1, x: 0 } }}
        whileHover={{ x: 4 }}
        whileTap={{ scale: 0.98 }}
        className="group relative flex w-full items-center gap-4 rounded-2xl border border-transparent px-3 py-2.5 text-left transition-all duration-300 hover:border-white/10 hover:bg-white/5 focus:outline-none focus-visible:border-accent/40"
      >
        {halo}
        <ProfileAvatar
          profile={profile}
          size="sm"
          showLock
          className="shadow-lg ring-2 ring-transparent transition-all duration-300 group-hover:ring-white/30 group-focus-visible:ring-accent"
        />
        <div className="min-w-0 flex-1">
          <p className="truncate text-base font-light tracking-wide text-text-primary">{name}</p>
          {profile.has_pin && (
            <p className="text-xs text-text-muted">
              {t("whoIsWatching.pinRequiredHint", { defaultValue: "Pedirá PIN" })}
            </p>
          )}
        </div>
      </m.button>
    );
  }

  return (
    <m.button
      {...common}
      variants={{ hidden: { opacity: 0, y: 16 }, show: { opacity: 1, y: 0 } }}
      whileHover={{ scale: 1.06, y: -4 }}
      whileTap={{ scale: 0.97 }}
      className="group relative flex flex-col items-center gap-4 focus:outline-none"
    >
      {halo}
      <ProfileAvatar
        profile={profile}
        size="lg"
        showLock
        className="shadow-2xl ring-2 ring-transparent transition-all duration-300 group-hover:ring-white/30 group-focus-visible:ring-accent group-focus-visible:ring-offset-4 group-focus-visible:ring-offset-transparent"
      />
      <span className="relative max-w-[10rem] truncate text-base font-light tracking-wide text-text-secondary transition-colors group-hover:text-text-primary">
        {name}
      </span>
    </m.button>
  );
}
