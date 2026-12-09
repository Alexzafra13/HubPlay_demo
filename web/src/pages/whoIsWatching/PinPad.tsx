import { useEffect, useRef } from "react";
import { m } from "framer-motion";
import { useTranslation } from "react-i18next";
import type { ProfileSummary } from "@/api/types";
import { profileName } from "@/utils/userDisplay";
import { ProfileAvatar } from "./ProfileAvatar";

const PIN_SLOTS = ["pin-1", "pin-2", "pin-3", "pin-4"] as const;

interface PinPadProps {
  profile: ProfileSummary;
  pin: string;
  onPinChange: (v: string) => void;
  onCancel: () => void;
  isLoading: boolean;
  errorMessage: string | null;
}

/** Cuatro casillas sobre un input invisible que recibe las teclas. */
export function PinPad({ profile, pin, onPinChange, onCancel, isLoading, errorMessage }: PinPadProps) {
  const { t } = useTranslation();
  const inputRef = useRef<HTMLInputElement>(null);
  const focusInput = () => inputRef.current?.focus();

  // Con efecto y no autoFocus: el lector de pantalla lo anunciaba dos veces.
  useEffect(() => {
    focusInput();
  }, []);
  useEffect(() => {
    if (errorMessage) focusInput();
  }, [errorMessage]);

  return (
    <m.div
      initial={{ opacity: 0, y: 8 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.3 }}
      className="flex w-full max-w-sm flex-col items-center gap-6"
    >
      <m.div animate={errorMessage ? { x: [0, -6, 6, -4, 4, 0] } : {}} transition={{ duration: 0.4 }}>
        <ProfileAvatar profile={profile} size="md" className="shadow-2xl" />
      </m.div>

      <div className="flex flex-col items-center gap-1">
        <h2 className="text-2xl font-light tracking-wide text-text-primary">{profileName(profile)}</h2>
        <p className="text-sm text-text-muted">{t("whoIsWatching.enterPin")}</p>
      </div>

      {/* Pulsar en cualquier casilla enfoca el input invisible. */}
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
          {PIN_SLOTS.map((slot, i) => {
            const filled = i < pin.length;
            const active = i === pin.length && !isLoading;
            return (
              <div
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
          onChange={(e) => onPinChange(e.target.value.replace(/[^0-9]/g, "").slice(0, 4))}
          aria-label={t("whoIsWatching.pinInputLabel")}
          className="absolute inset-0 size-full cursor-pointer opacity-0"
          disabled={isLoading}
        />
      </div>

      <div className="h-5">
        {errorMessage ? (
          <m.p initial={{ opacity: 0 }} animate={{ opacity: 1 }} className="text-center text-sm text-error">
            {errorMessage}
          </m.p>
        ) : (
          isLoading && (
            <p className="text-center text-sm text-text-muted">
              {t("whoIsWatching.unlocking", { defaultValue: "Desbloqueando…" })}
            </p>
          )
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
