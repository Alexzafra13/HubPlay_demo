import { useState } from "react";
import { useTranslation } from "react-i18next";
import { SkipBackIcon, SkipForwardIcon } from "./icons";
import { PLAYER_GLASS } from "./playerGlass";

const DIRS = {
  back: { delta: -10, label: "playerControls.skipBack", nudge: "animate-[hp-skip-nudge-back_280ms_ease-out]", Icon: SkipBackIcon },
  fwd: { delta: 10, label: "playerControls.skipForward", nudge: "animate-[hp-skip-nudge-fwd_280ms_ease-out]", Icon: SkipForwardIcon },
};

/** Salto de ±10 s: el arco del icono gira hacia el salto al pulsar. */
export function SkipButton({ dir, onSkip }: { dir: "back" | "fwd"; onSkip: (deltaSeconds: number) => void }) {
  const { t } = useTranslation();
  // Como `key`, vuelve a lanzar la animación en cada pulsación.
  const [pulse, setPulse] = useState(0);
  const { delta, label, nudge, Icon } = DIRS[dir];

  return (
    <button
      type="button"
      onClick={() => {
        onSkip(delta);
        setPulse((n) => n + 1);
      }}
      className={`${PLAYER_GLASS} inline-flex size-12 sm:size-14 items-center justify-center rounded-full text-white/90 transition-colors hover:bg-white/15 hover:text-white cursor-pointer`}
      aria-label={t(label)}
    >
      <span key={pulse} className={pulse > 0 ? `inline-flex ${nudge}` : "inline-flex"}>
        <Icon />
      </span>
    </button>
  );
}
