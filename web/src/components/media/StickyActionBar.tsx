import { useEffect, useState, type RefObject } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { AnimatePresence, m } from "framer-motion";
import { HubGlass } from "@/components/liquid-glass/HubGlass";
import { useIsMobile } from "@/hooks/useIsMobile";

interface StickyActionBarProps {
  /** Fila de acciones del hero: la barra sale cuando deja de verse. */
  anchorRef: RefObject<HTMLElement | null>;
  onPlay?: () => void;
  playLabel?: string;
  onToggleFavorite?: () => void;
  isFavorite: boolean;
}

// Móvil: al bajar por la ficha (reparto, episodios), "Reproducir" y
// favorito quedan a mano en una pastilla de cristal sobre la barra de
// pestañas. En escritorio no hace falta: la pantalla es ancha y baja poco.
export function StickyActionBar({ anchorRef, onPlay, playLabel, onToggleFavorite, isFavorite }: StickyActionBarProps) {
  const { t } = useTranslation();
  const isMobile = useIsMobile();
  const [anchorVisible, setAnchorVisible] = useState(true);

  useEffect(() => {
    const el = anchorRef.current;
    if (!el || !isMobile) return;
    const io = new IntersectionObserver(([entry]) => setAnchorVisible(entry.isIntersecting));
    io.observe(el);
    return () => io.disconnect();
  }, [anchorRef, isMobile]);

  const show = isMobile && !anchorVisible && !!onPlay;

  return createPortal(
    <AnimatePresence>
      {show && (
        <m.div
          initial={{ opacity: 0, y: 16 }}
          animate={{ opacity: 1, y: 0 }}
          exit={{ opacity: 0, y: 16 }}
          transition={{ type: "spring", stiffness: 420, damping: 34 }}
          className="fixed inset-x-3 z-40 md:hidden"
          // Encima de la barra de pestañas (52 px + 2×4 px de margen + 10 px).
          style={{ bottom: "calc(env(safe-area-inset-bottom) + 84px)" }}
        >
          <div data-glass-host="" className="relative flex items-center gap-2 rounded-full border border-white/15 bg-white/10 p-1.5 backdrop-blur-md">
            <HubGlass swell={false} tint={0.45} blur={2} />
            <button
              type="button"
              onClick={() => onPlay?.()}
              data-glass-host=""
              className="relative flex h-11 flex-1 items-center justify-center gap-2 rounded-full bg-accent text-[15px] font-semibold text-white"
            >
              <HubGlass material="tinted" />
              <svg className="size-5" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
                <path d="M8 5v14l11-7z" />
              </svg>
              {playLabel ?? t("common.play")}
            </button>
            {onToggleFavorite && (
              <button
                type="button"
                onClick={onToggleFavorite}
                data-glass-host=""
                className="relative flex size-11 flex-shrink-0 items-center justify-center rounded-full border border-white/20 bg-black/40"
                aria-label={isFavorite ? t("itemDetail.removeFromFavorites") : t("itemDetail.addToFavorites")}
              >
                <HubGlass tint={0.55} />
                <svg
                  className={`size-5 ${isFavorite ? "text-error fill-error" : "text-white"}`}
                  viewBox="0 0 24 24"
                  fill={isFavorite ? "currentColor" : "none"}
                  stroke="currentColor"
                  strokeWidth={2}
                  aria-hidden
                >
                  <path
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    d="M20.84 4.61a5.5 5.5 0 00-7.78 0L12 5.67l-1.06-1.06a5.5 5.5 0 00-7.78 7.78l1.06 1.06L12 21.23l7.78-7.78 1.06-1.06a5.5 5.5 0 000-7.78z"
                  />
                </svg>
              </button>
            )}
          </div>
        </m.div>
      )}
    </AnimatePresence>,
    document.body,
  );
}
