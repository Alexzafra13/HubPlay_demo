import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { m } from "framer-motion";
import type { ProfileSummary } from "@/api/types";
import { avatarColorForUser } from "@/utils/avatarColor";
import { getInitials } from "@/utils/userDisplay";
import { lighten, darken } from "./colorShift";

// Identificadores estables para los 4 slots del PIN. Los usamos como
// React key en lugar del índice del map: las posiciones son fijas y
// el lint penaliza key={i}.
const PIN_DIGIT_SLOTS = ["pin-1", "pin-2", "pin-3", "pin-4"] as const;

interface PinPadProps {
  profile: ProfileSummary;
  pin: string;
  onPinChange: (v: string) => void;
  onCancel: () => void;
  isLoading: boolean;
  errorMessage: string | null;
}

export function PinPad({
  profile,
  pin,
  onPinChange,
  onCancel,
  isLoading,
  errorMessage,
}: PinPadProps) {
  const { t } = useTranslation();
  const palette = avatarColorForUser(profile);
  const initials = getInitials({
    display_name: profile.display_name,
    username: profile.username,
  });
  const inputRef = useRef<HTMLInputElement>(null);

  const focusInput = () => inputRef.current?.focus();

  // Foco inicial gestionado con effect en lugar de autoFocus: evita
  // que el lector de pantalla anuncie el campo dos veces y mantiene
  // el control en el componente.
  useEffect(() => {
    focusInput();
  }, []);

  useEffect(() => {
    if (errorMessage) {
      focusInput();
    }
  }, [errorMessage]);

  return (
    <m.div
      initial={{ opacity: 0, y: 8 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.3 }}
      className="flex w-full max-w-sm flex-col items-center gap-6"
    >
      <m.div
        className="relative flex size-28 items-center justify-center overflow-hidden rounded-full text-3xl font-extralight text-white shadow-2xl"
        style={{
          background: `linear-gradient(160deg, ${lighten(palette.background, 0.12)}, ${palette.background} 45%, ${darken(palette.background, 0.18)})`,
        }}
        animate={errorMessage ? { x: [0, -6, 6, -4, 4, 0] } : {}}
        transition={{ duration: 0.4 }}
      >
        <span
          aria-hidden
          className="pointer-events-none absolute inset-0 bg-gradient-to-b from-white/10 via-transparent to-transparent"
        />
        {initials}
      </m.div>

      <div className="flex flex-col items-center gap-1">
        <h2 className="text-2xl font-light tracking-wide text-text-primary">
          {profile.display_name || profile.username.split("/").pop()}
        </h2>
        <p className="text-sm text-text-muted">{t("whoIsWatching.enterPin")}</p>
      </div>

      {/* role="presentation" + onKeyDown espejo del onClick: el wrapper
          permite clickar/teclar cualquier parte de los dígitos del PIN
          para enfocar el input invisible que está debajo. No es un
          elemento interactivo propio; sólo redirige el foco. */}
      <div
        role="presentation"
        className="relative flex flex-col items-center gap-3"
        onClick={focusInput}
        onKeyDown={(e) => {
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            focusInput();
          }
        }}
      >
        <div className="flex gap-3">
          {PIN_DIGIT_SLOTS.map((slot, i) => {
            const filled = i < pin.length;
            const active = i === pin.length && !isLoading;
            return (
              <div
                // Slots con key string estable y única, no derivada del
                // índice (satisface no-array-index-as-key).
                key={slot}
                className={[
                  "flex h-14 w-12 items-center justify-center rounded-lg border-2 transition-all",
                  filled
                    ? "border-accent bg-accent/5"
                    : active
                      ? "border-accent/60 ring-4 ring-accent/15"
                      : "border-border bg-bg-card/40",
                ].join(" ")}
              >
                {filled && (
                  <m.span
                    initial={{ scale: 0.95, opacity: 0 }}
                    animate={{ scale: 1, opacity: 1 }}
                    transition={{ type: "spring", stiffness: 500, damping: 25 }}
                    className="block size-3 rounded-full bg-text-primary"
                  />
                )}
              </div>
            );
          })}
        </div>

        <input
          ref={inputRef}
          type="tel"
          inputMode="numeric"
          pattern="[0-9]*"
          autoComplete="off"
          maxLength={4}
          value={pin}
          onChange={(e) =>
            onPinChange(e.target.value.replace(/[^0-9]/g, "").slice(0, 4))
          }
          aria-label={t("whoIsWatching.pinInputLabel")}
          className="absolute inset-0 size-full cursor-pointer opacity-0"
          disabled={isLoading}
        />
      </div>

      <div className="h-5">
        {errorMessage && (
          <m.p
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            className="text-center text-sm text-error"
          >
            {errorMessage}
          </m.p>
        )}
        {isLoading && !errorMessage && (
          <p className="text-center text-sm text-text-muted">
            {t("whoIsWatching.unlocking", { defaultValue: "Desbloqueando…" })}
          </p>
        )}
      </div>

      <button
        type="button"
        onClick={onCancel}
        disabled={isLoading}
        className="text-sm text-text-muted transition-colors hover:text-text-primary disabled:cursor-not-allowed disabled:opacity-50"
      >
        {t("common.cancel")}
      </button>
    </m.div>
  );
}
