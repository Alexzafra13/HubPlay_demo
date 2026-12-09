// WhoIsWatching — cinematic profile picker. Shown after login (and
// via TopBar "Cambiar perfil") whenever the current account has
// more than one profile in the tree (parent + ≥1 child). Solo
// accounts skip this screen entirely and go straight to /.
//
// Layout brief:
//
//   - "with content" (≥ 4 items in the catalogue have a poster):
//     two-column split. Left column owns the picker (title +
//     circular avatars + bottom rail). Right column is a visible
//     poster wall — actual posters at full opacity, not the
//     ambient blur-mosaic — so the page reads "this is YOUR
//     media platform" instead of "generic auth screen".
//
//   - "fresh install": single column, picker centred. The aurora
//     gradients carry the canvas alone; no empty wall on the
//     right. Same vibe as the Login page.
//
// Avatars are circular (matching the TopBar), generously sized,
// with a halo of the profile's palette colour bleeding behind
// on hover/focus. The hovered profile also tints the page-level
// ambient — a soft radial bleed in that colour follows the cursor.

import { useEffect, useMemo, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { m } from "framer-motion";
import { LogOut } from "lucide-react";
import { ArrowLeft } from "lucide-react";
import {
  useItems,
  useLogout,
  useMe,
  useProfiles,
  useSwitchProfile,
} from "@/api/hooks";
import type { MediaItem, ProfileSummary } from "@/api/types";
import { useAuthStore } from "@/store/auth";
import { Spinner } from "@/components/common";
import { avatarColorForUser } from "@/utils/avatarColor";
import { safeReturnTo } from "@/utils/returnTo";
import { BrandWordmark } from "@/components/layout/BrandWordmark";
import { PinPad } from "@/components/profiles/PinPad";
import { ProfilePicker } from "@/components/profiles/ProfilePicker";
import { CinematicBackdrop, PosterWall } from "@/components/profiles/ProfileBackdrop";

// Minimum posters the catalogue must surface before we promote the
// "two-column with poster wall" layout. Below this, the wall would
// look sparse and we get a better-looking single-column instead.
const MIN_POSTERS_FOR_WALL = 4;

export default function WhoIsWatching() {
  const { t } = useTranslation();
  const { data: profiles, isLoading, error } = useProfiles();
  const { data: me } = useMe();
  const { user, refreshMe, logout: clearLocalAuth } = useAuthStore();
  const navigate = useNavigate();
  // Destino tras elegir perfil: lo que el usuario pidió antes del login
  // (p.ej. /link?code=… del QR) o "/" — ver utils/returnTo.ts.
  const returnTo = safeReturnTo(useLocation().state);
  const switchProfile = useSwitchProfile();
  const logoutMutation = useLogout();

  const [selected, setSelected] = useState<ProfileSummary | null>(null);
  const [pin, setPin] = useState("");
  const [pinError, setPinError] = useState<string | null>(null);
  const [pinAttempting, setPinAttempting] = useState(false);
  const [hoveredProfileId, setHoveredProfileId] = useState<string | null>(null);

  // Catalogue slice for the right-side poster wall + the ambient
  // hover bleed. One fetch, two consumers. Failures are non-fatal:
  // the picker degrades to a single-column aurora layout.
  const { data: itemsData } = useItems(
    { limit: 12, sort_by: "date_added", sort_order: "desc" },
    { staleTime: 5 * 60 * 1000, retry: false },
  );
  const posters = useMemo(() => {
    const items = (itemsData?.items ?? []) as MediaItem[];
    // flatMap = map + filter en una pasada. Mantiene el slice(0, 6) al
    // final para no construir más entradas de las necesarias en
    // librerías grandes.
    return items
      .flatMap((it) =>
        it.poster_url
          ? [{ id: it.id, src: it.poster_url, title: it.title }]
          : [],
      )
      .slice(0, 6);
  }, [itemsData]);

  const showWall = posters.length >= MIN_POSTERS_FOR_WALL;

  useEffect(() => {
    if (!isLoading && !error && profiles && profiles.length <= 1) {
      navigate(returnTo, { replace: true });
    }
  }, [isLoading, error, profiles, navigate, returnTo]);

  // The hovered profile drives the page-level ambient tint behind
  // the picker. Computed up here (before the early returns below)
  // because hooks must always run in the same order — moving this
  // useMemo past an `if (isLoading) return ...` would be a real
  // rules-of-hooks violation.
  const hoveredHex = useMemo(() => {
    if (!hoveredProfileId) return null;
    const p = profiles?.find((x) => x.id === hoveredProfileId);
    return p ? avatarColorForUser(p).background : null;
  }, [hoveredProfileId, profiles]);

  if (isLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-bg-base">
        <Spinner size="lg" />
      </div>
    );
  }

  const profilesMissing = !profiles || profiles.length === 0;
  if (error || profilesMissing) {
    return (
      <div className="relative flex min-h-screen flex-col items-center justify-center overflow-hidden bg-bg-base px-6 py-12">
        <CinematicBackdrop hoveredHex={null} hasWall={false} />
        <div className="relative z-10 flex max-w-md flex-col items-center gap-5 text-center">
          <BrandWordmark height={48} className="opacity-90" />
          <h2 className="text-xl font-semibold text-text-primary">
            {t("whoIsWatching.loadFailedTitle", {
              defaultValue: "No pudimos cargar los perfiles",
            })}
          </h2>
          <p className="text-sm text-text-muted">
            {error
              ? error.message
              : t("whoIsWatching.loadFailedHint", {
                  defaultValue:
                    "El servidor no devolvió ningún perfil para esta cuenta. Pulsa reintentar; si persiste, cierra sesión y vuelve a entrar.",
                })}
          </p>
          <div className="flex gap-2">
            <button
              type="button"
              onClick={() => navigate("/", { replace: true })}
              className="rounded-full border border-white/10 bg-white/5 px-4 py-2 text-xs text-text-secondary backdrop-blur-md transition-all hover:border-white/20 hover:bg-white/10 hover:text-text-primary"
            >
              {t("whoIsWatching.continueAnyway", {
                defaultValue: "Continuar al inicio",
              })}
            </button>
            <button
              type="button"
              onClick={() => void handleSignOut()}
              className="inline-flex items-center gap-1.5 rounded-full border border-red-500/20 bg-red-500/5 px-4 py-2 text-xs text-red-400/85 backdrop-blur-md transition-all hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-400"
            >
              <LogOut className="size-3.5" />
              {t("whoIsWatching.signOut", {
                defaultValue: "Cerrar sesión",
              })}
            </button>
          </div>
        </div>
      </div>
    );
  }

  async function pickProfile(profile: ProfileSummary) {
    setSelected(profile);
    setPin("");
    setPinError(null);
    if (!profile.has_pin) {
      await commitSwitch(profile, "");
    }
  }

  async function commitSwitch(profile: ProfileSummary, p: string) {
    setPinError(null);
    setPinAttempting(true);
    try {
      if (profile.id === user?.id) {
        navigate(returnTo, { replace: true });
        return;
      }
      await switchProfile.mutateAsync({ profileId: profile.id, pin: p });
      await refreshMe?.();
      navigate(returnTo, { replace: true });
    } catch {
      setPinError(t("whoIsWatching.errorWrongPin"));
      setPin("");
    } finally {
      setPinAttempting(false);
    }
  }

  async function handleSignOut() {
    try {
      await logoutMutation.mutateAsync();
    } finally {
      clearLocalAuth();
      navigate("/login", { replace: true });
    }
  }

  const canManage = me?.role === "admin";

  // The picker block (title + avatars + rail) is shared between
  // the single-column and split layouts. Pulled to a local
  // Render del picker movido al componente <ProfilePicker /> debajo;
  // antes vivía como closure inline (`const renderPicker = …`) en
  // render, lo que rompía la reconciliación y disparaba la regla
  // `react-doctor/no-render-in-render`. Como componente real React
  // puede memoizarlo y diff-arlo correctamente entre renders.

  return (
    <div
      className="relative flex min-h-screen flex-col items-center overflow-hidden bg-bg-base px-6 py-10 sm:py-14"
      onMouseLeave={() => setHoveredProfileId(null)}
    >
      <CinematicBackdrop hoveredHex={hoveredHex} hasWall={showWall} />

      {/* Back button — top-left. The picker is reachable both from
          a fresh login (where "back" goes nowhere) AND from
          TopBar → Cambiar perfil (where "back" should drop the
          user back into the home shell on their current profile).
          We always navigate to "/" rather than navigate(-1):
          history-back from a fresh login lands on /login again,
          which traps the user. "/" is the right answer in both
          flows because ProtectedRoute will keep them
          authenticated. */}
      <m.button
        type="button"
        onClick={() => navigate("/")}
        initial={{ opacity: 0, x: -8 }}
        animate={{ opacity: 1, x: 0 }}
        transition={{ duration: 0.4 }}
        className="absolute left-4 top-4 z-20 inline-flex items-center gap-1.5 rounded-full border border-white/10 bg-white/5 px-3 py-1.5 text-xs text-text-secondary backdrop-blur-md transition-all hover:border-white/20 hover:bg-white/10 hover:text-text-primary sm:left-6 sm:top-6"
        aria-label={t("whoIsWatching.back", { defaultValue: "Volver" })}
      >
        <ArrowLeft className="size-3.5" />
        {t("whoIsWatching.back", { defaultValue: "Volver" })}
      </m.button>

      {/* Logo — sized big enough to read as a brand mark, not a
          favicon. Keeps to the top of the viewport so the picker
          doesn't fight for attention with it. */}
      <m.div
        initial={{ opacity: 0, y: -8 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.5 }}
        className="relative z-10 mb-10 sm:mb-14"
      >
        <BrandWordmark height={56} className="opacity-95" />
      </m.div>

      <div className="relative z-10 flex w-full flex-1 items-center justify-center">
        {selected && selected.has_pin ? (
          <PinPad
            profile={selected}
            pin={pin}
            onPinChange={(next) => {
              setPin(next);
              setPinError(null);
              if (next.length === 4 && !pinAttempting) {
                void commitSwitch(selected, next);
              }
            }}
            onCancel={() => {
              setSelected(null);
              setPin("");
              setPinError(null);
            }}
            isLoading={pinAttempting}
            errorMessage={pinError}
          />
        ) : showWall ? (
          // Two-column split. Picker on the left, poster wall on
          // the right. The grid is `auto / minmax(0, 1fr)` so the
          // wall consumes the slack — picker stays at its natural
          // width, posters fill whatever's left up to a sensible
          // cap (max-w-3xl).
          <div className="grid w-full max-w-7xl items-center gap-12 lg:grid-cols-[auto_minmax(0,1fr)] lg:gap-20">
            <ProfilePicker
              alignment="start"
              profiles={profiles}
              canManage={canManage}
              onPickProfile={pickProfile}
              onHoverProfile={setHoveredProfileId}
              onSignOut={handleSignOut}
              onManageProfiles={() => navigate("/admin/users")}
            />
            <div className="flex justify-center lg:justify-end">
              <PosterWall posters={posters} />
            </div>
          </div>
        ) : (
          // Single column when there isn't enough catalogue art
          // to fill a wall. The aurora carries the canvas alone
          // so the page still feels deliberate, not under-built.
          <ProfilePicker
            alignment="center"
            profiles={profiles}
            canManage={canManage}
            onPickProfile={pickProfile}
            onHoverProfile={setHoveredProfileId}
            onSignOut={handleSignOut}
            onManageProfiles={() => navigate("/admin/users")}
          />
        )}
      </div>
    </div>
  );
}
