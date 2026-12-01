import type { CSSProperties, FC, ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { VolumeHighIcon, VolumeLowIcon, VolumeMutedIcon } from "./icons";

interface ControlButtonProps {
  label: string;
  onClick: () => void;
  pressed?: boolean;
  style?: CSSProperties;
  className?: string;
  children: ReactNode;
}

/** Botón de icono de la barra del reproductor. */
export const ControlButton: FC<ControlButtonProps> = ({ label, onClick, pressed, style, className = "", children }) => (
  <button
    type="button"
    onClick={onClick}
    style={style}
    className={`cursor-pointer rounded-[--radius-sm] p-2 text-white/80 transition-colors hover:bg-white/10 hover:text-white sm:p-1.5 ${className}`}
    aria-label={label}
    aria-pressed={pressed}
  >
    {children}
  </button>
);

interface VolumeControlProps {
  volume: number;
  isMuted: boolean;
  onVolumeChange: (v: number) => void;
  onToggleMute: () => void;
}

/** Silenciar y, en escritorio, barra de volumen al pasar el ratón. En
 *  móvil solo el botón: el volumen va con las teclas del teléfono. */
export const VolumeControl: FC<VolumeControlProps> = ({ volume, isMuted, onVolumeChange, onToggleMute }) => {
  const { t } = useTranslation();
  const Icon = isMuted || volume === 0 ? VolumeMutedIcon : volume < 0.5 ? VolumeLowIcon : VolumeHighIcon;
  return (
    <div className="group/vol flex items-center gap-1">
      <ControlButton label={isMuted ? t("playerControls.unmute") : t("playerControls.mute")} onClick={onToggleMute}>
        <Icon />
      </ControlButton>
      <div className="hidden w-0 overflow-hidden transition-all duration-200 group-hover/vol:w-20 sm:block">
        <input
          type="range"
          min={0}
          max={1}
          step={0.01}
          value={isMuted ? 0 : volume}
          onChange={(e) => onVolumeChange(Number(e.target.value))}
          className="h-1 w-20 cursor-pointer accent-accent"
          aria-label={t("playerControls.volume")}
        />
      </div>
    </div>
  );
};
