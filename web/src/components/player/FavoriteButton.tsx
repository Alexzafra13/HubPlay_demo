import { useState } from "react";
import { useTranslation } from "react-i18next";
import { HeartIcon } from "./icons";
import { PLAYER_GLASS_BTN } from "./playerGlass";

/** Corazón de favorito: al pulsarlo late y suelta un anillo de luz. */
export function FavoriteButton({ isFavorite, onToggle }: { isFavorite: boolean; onToggle: () => void }) {
  const { t } = useTranslation();
  // Como `key`, vuelve a lanzar la animación en cada pulsación.
  const [pulse, setPulse] = useState(0);

  return (
    <button
      type="button"
      onClick={() => {
        setPulse((n) => n + 1);
        onToggle();
      }}
      className={`relative ${PLAYER_GLASS_BTN}`}
      style={isFavorite ? { color: "var(--color-accent-light)" } : undefined}
      aria-label={
        isFavorite
          ? t("playerControls.favoriteRemove")
          : t("playerControls.favoriteAdd")
      }
      aria-pressed={isFavorite}
    >
      {pulse > 0 && (
        <span
          key={`ring-${pulse}`}
          aria-hidden="true"
          className="pointer-events-none absolute inset-1 rounded-full animate-[hp-fav-ring_520ms_ease-out_forwards]"
          style={{ boxShadow: "0 0 0 1.5px var(--color-accent), 0 0 14px var(--color-accent-glow)" }}
        />
      )}
      <span
        key={`heart-${pulse}`}
        className={
          pulse > 0
            ? "inline-flex animate-[hp-fav-burst_450ms_ease-out]"
            : "inline-flex"
        }
      >
        <HeartIcon filled={isFavorite} />
      </span>
    </button>
  );
}
