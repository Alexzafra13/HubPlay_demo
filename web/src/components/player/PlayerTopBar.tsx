import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { BackIcon } from "./icons";
import { PLAYER_GLASS, PLAYER_GLASS_BTN } from "./playerGlass";

interface PlayerTopBarProps {
  onClose: () => void;
  title?: string;
  logoUrl?: string;
  right?: ReactNode;
}

/** Arriba: volver + logo o título, y un hueco a la derecha. */
export function PlayerTopBar({ onClose, title, logoUrl, right }: PlayerTopBarProps) {
  const { t } = useTranslation();
  return (
    <div className="relative flex items-center gap-3 px-4 pt-4">
      <button
        type="button"
        onClick={onClose}
        className={`${PLAYER_GLASS} ${PLAYER_GLASS_BTN}`}
        aria-label={t("playerControls.back")}
      >
        <BackIcon />
      </button>
      {logoUrl ? (
        <img
          src={logoUrl}
          alt={title ?? ""}
          loading="eager"
          decoding="async"
          className="h-8 sm:h-10 max-w-[60vw] sm:max-w-[40vw] w-auto object-contain object-left drop-shadow-[0_2px_12px_rgba(0,0,0,0.7)]"
        />
      ) : title ? (
        <h2 className="text-sm font-medium text-white/90 truncate">
          {title}
        </h2>
      ) : null}
      {right && <div className="ml-auto flex min-w-0 items-center gap-2">{right}</div>}
    </div>
  );
}
