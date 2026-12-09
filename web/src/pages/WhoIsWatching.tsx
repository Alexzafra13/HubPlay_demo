// "¿Quién está viendo?": tras el login (o desde "Cambiar perfil") si la
// cuenta tiene perfiles. Con al menos 4 pósters en el catálogo, el
// selector va en columna y al lado un muro de pósters; si no, centrado.

import { useEffect, useMemo, useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import { m } from "framer-motion";
import { ArrowLeft } from "lucide-react";
import { useItems, useLogout, useMe, useProfiles, useSwitchProfile } from "@/api/hooks";
import type { ProfileSummary } from "@/api/types";
import { useAuthStore } from "@/store/auth";
import { Spinner } from "@/components/common";
import { avatarColorForUser } from "@/utils/avatarColor";
import { safeReturnTo } from "@/utils/returnTo";
import { BrandWordmark } from "@/components/layout/BrandWordmark";
import { Backdrop, PosterWall } from "./whoIsWatching/Backdrop";
import { PinPad } from "./whoIsWatching/PinPad";
import { PillButton, ProfilePicker, SignOutButton } from "./whoIsWatching/ProfilePicker";

const MIN_POSTERS_FOR_WALL = 4;

export default function WhoIsWatching() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  // Adonde iba el usuario antes del login (p. ej. /link?code=… del QR).
  const returnTo = safeReturnTo(useLocation().state);
  const { data: profiles, isLoading, error } = useProfiles();
  const { data: me } = useMe();
  const { user, refreshMe, logout: clearLocalAuth } = useAuthStore();
  const switchProfile = useSwitchProfile();
  const logoutMutation = useLogout();

  const [selected, setSelected] = useState<ProfileSummary | null>(null);
  const [pin, setPin] = useState("");
  const [pinError, setPinError] = useState<string | null>(null);
  const [pinAttempting, setPinAttempting] = useState(false);
  const [hoveredProfileId, setHoveredProfileId] = useState<string | null>(null);

  // Decorado con lo último añadido. Si falla, el selector va solo.
  const { data: itemsData } = useItems(
    { limit: 12, sort_by: "date_added", sort_order: "desc" },
    { staleTime: 5 * 60 * 1000, retry: false },
  );
  const { posters, backdrops } = useMemo(() => {
    const items = itemsData?.items ?? [];
    const posters = items.flatMap((it) => (it.poster_url ? [{ id: it.id, src: it.poster_url }] : [])).slice(0, 6);
    const showWall = posters.length >= MIN_POSTERS_FOR_WALL;
    return {
      posters: showWall ? posters : [],
      backdrops: showWall ? [] : items.flatMap((it) => (it.backdrop_url ? [it.backdrop_url] : [])),
    };
  }, [itemsData]);

  // Cuentas sin perfiles: directo a donde iban.
  useEffect(() => {
    if (!isLoading && !error && profiles && profiles.length <= 1) {
      navigate(returnTo, { replace: true });
    }
  }, [isLoading, error, profiles, navigate, returnTo]);

  const hovered = profiles?.find((p) => p.id === hoveredProfileId);
  const hoveredHex = hovered ? avatarColorForUser(hovered).background : null;

  async function handleSignOut() {
    try {
      await logoutMutation.mutateAsync();
    } finally {
      clearLocalAuth();
      navigate("/login", { replace: true });
    }
  }

  if (isLoading) {
    return (
      <div className="flex min-h-screen items-center justify-center bg-bg-base">
        <Spinner size="lg" />
      </div>
    );
  }

  if (error || !profiles?.length) {
    return (
      <div className="relative flex min-h-screen flex-col items-center justify-center overflow-hidden bg-bg-base px-6 py-12">
        <Backdrop hoveredHex={null} backdrops={[]} />
        <div className="relative z-10 flex max-w-md flex-col items-center gap-5 text-center">
          <BrandWordmark height={48} className="opacity-90" />
          <h2 className="text-xl font-semibold text-text-primary">
            {t("whoIsWatching.loadFailedTitle", { defaultValue: "No pudimos cargar los perfiles" })}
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
            <PillButton onClick={() => navigate("/", { replace: true })}>
              {t("whoIsWatching.continueAnyway", { defaultValue: "Continuar al inicio" })}
            </PillButton>
            <SignOutButton onClick={() => void handleSignOut()} />
          </div>
        </div>
      </div>
    );
  }

  async function commitSwitch(profile: ProfileSummary, p: string) {
    setPinError(null);
    setPinAttempting(true);
    try {
      if (profile.id !== user?.id) {
        await switchProfile.mutateAsync({ profileId: profile.id, pin: p });
        await refreshMe?.();
      }
      navigate(returnTo, { replace: true });
    } catch {
      setPinError(t("whoIsWatching.errorWrongPin"));
      setPin("");
    } finally {
      setPinAttempting(false);
    }
  }

  function pickProfile(profile: ProfileSummary) {
    setSelected(profile);
    setPin("");
    setPinError(null);
    if (!profile.has_pin) void commitSwitch(profile, "");
  }

  const picker = (alignment: "center" | "start") => (
    <ProfilePicker
      alignment={alignment}
      profiles={profiles}
      canManage={me?.role === "admin"}
      onPickProfile={pickProfile}
      onHoverProfile={setHoveredProfileId}
      onSignOut={() => void handleSignOut()}
      onManageProfiles={() => navigate("/admin/users")}
    />
  );

  return (
    <div
      className="relative flex min-h-screen flex-col items-center overflow-hidden bg-bg-base px-6 py-10 sm:py-14"
      onMouseLeave={() => setHoveredProfileId(null)}
    >
      <Backdrop hoveredHex={hoveredHex} backdrops={backdrops} />

      {/* Siempre a "/": tras un login, history.back volvería al login. */}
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

      <m.div
        initial={{ opacity: 0, y: -8 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.5 }}
        className="relative z-10 mb-10 sm:mb-14"
      >
        <BrandWordmark height={56} className="opacity-95" />
      </m.div>

      <div className="relative z-10 flex w-full flex-1 items-center justify-center">
        {selected?.has_pin ? (
          <PinPad
            profile={selected}
            pin={pin}
            onPinChange={(next) => {
              setPin(next);
              setPinError(null);
              if (next.length === 4 && !pinAttempting) void commitSwitch(selected, next);
            }}
            onCancel={() => {
              setSelected(null);
              setPin("");
              setPinError(null);
            }}
            isLoading={pinAttempting}
            errorMessage={pinError}
          />
        ) : posters.length > 0 ? (
          <div className="grid w-full max-w-7xl items-center gap-12 lg:grid-cols-[auto_minmax(0,1fr)] lg:gap-20">
            {picker("start")}
            <div className="flex justify-center lg:justify-end">
              <PosterWall posters={posters} />
            </div>
          </div>
        ) : (
          picker("center")
        )}
      </div>
    </div>
  );
}
