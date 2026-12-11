import { useEffect, useRef, useState } from "react";
import type { FC } from "react";
import { useTranslation } from "react-i18next";
import { PLAYER_GLASS_SURFACE } from "./playerGlass";

export interface UpNextInfo {
  title: string;
  seasonNumber?: number | null;
  episodeNumber?: number | null;
  posterUrl?: string | null;
  backdropUrl?: string | null;
}

interface UpNextOverlayProps {
  nextUp: UpNextInfo;
  /** Auto-advance: call this when the user confirms or the timer expires. */
  onPlayNow: () => void;
  /** Cancel: dismiss the overlay; the player stays on the ended frame. */
  onCancel: () => void;
  /** Countdown duration in seconds. Defaults to 5 (Plex-like). */
  durationSeconds?: number;
}

const DEFAULT_DURATION = 5;
const TICK_MS = 100; // smooth circular progress without melting CPU

/**
 * Episode label like `S2 · E5` when both numbers are available, just
 * the season or episode otherwise. Pure helper so the JSX stays clean.
 */
function formatEpisodeCode(season?: number | null, episode?: number | null): string | null {
  if (season != null && episode != null) {
    return `S${season} · E${episode}`;
  }
  if (season != null) return `S${season}`;
  if (episode != null) return `E${episode}`;
  return null;
}

/**
 * UpNextOverlay — countdown card prompting auto-advance to the next
 * episode. Shown when the previous video fires `ended` and the parent
 * supplied `nextUp` metadata. The overlay owns the timer; the parent
 * only sees the binary outcome (confirm or cancel).
 *
 * Behaviour:
 *  - 5-second countdown by default.
 *  - "Play now" or timer expiry → onPlayNow().
 *  - "Cancel" or Escape key → onCancel(); parent leaves the player on
 *    the ended frame.
 *  - The whole card is keyboard-focused on mount so screen readers
 *    announce the prompt and Esc / Tab work without an extra click.
 */
const UpNextOverlay: FC<UpNextOverlayProps> = ({
  nextUp,
  onPlayNow,
  onCancel,
  durationSeconds = DEFAULT_DURATION,
}) => {
  const { t } = useTranslation();
  const [remaining, setRemaining] = useState(durationSeconds);
  const playRef = useRef(onPlayNow);
  // Keep the latest callback in a ref so the timer effect can stay
  // dependency-free without going stale. The countdown should not
  // restart just because the parent re-renders. Sync via useEffect
  // (not render-phase assignment) so React's strict mode + the
  // React Compiler stop flagging the ref mutation.
  useEffect(() => {
    playRef.current = onPlayNow;
  }, [onPlayNow]);

  useEffect(() => {
    const start = Date.now();
    const interval = window.setInterval(() => {
      const elapsed = (Date.now() - start) / 1000;
      const left = Math.max(0, durationSeconds - elapsed);
      setRemaining(left);
      if (left <= 0) {
        window.clearInterval(interval);
        playRef.current();
      }
    }, TICK_MS);
    return () => window.clearInterval(interval);
  }, [durationSeconds]);

  // Patrón "latest value via ref" — el listener se monta una vez en
  // mount/unmount, no se re-suscribe cada vez que el padre cambia la
  // identidad de onCancel.
  const cancelRef = useRef(onCancel);
  useEffect(() => {
    cancelRef.current = onCancel;
  }, [onCancel]);

  useEffect(() => {
    const handleEsc = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        cancelRef.current();
      }
    };
    document.addEventListener("keydown", handleEsc);
    return () => document.removeEventListener("keydown", handleEsc);
  }, []);

  const code = formatEpisodeCode(nextUp.seasonNumber, nextUp.episodeNumber);
  const progress = 1 - Math.min(1, Math.max(0, remaining / durationSeconds));
  const seconds = Math.ceil(remaining);

  return (
    <div
      role="dialog"
      data-testid="upnext-overlay"
      aria-live="polite"
      aria-label={t("upNext.title")}
      className={`${PLAYER_GLASS_SURFACE} flex w-full max-w-md gap-4 rounded-[28px] p-4`}
    >
      {/* Thumb. Falls back to a tinted block when no art available so
          the layout doesn't collapse and the overlay still reads as a
          discrete card. */}
      <div className="relative h-24 w-40 shrink-0 overflow-hidden rounded-2xl bg-white/10">
        {nextUp.backdropUrl || nextUp.posterUrl ? (
          <img
            src={nextUp.backdropUrl ?? nextUp.posterUrl ?? ""}
            alt=""
            className="size-full object-cover"
          />
        ) : (
          <div className="absolute inset-0 bg-gradient-to-br from-white/15 to-white/5" />
        )}
        <div className="absolute inset-0 bg-gradient-to-t from-black/60 to-transparent" />
        {code && (
          <span className="absolute bottom-1 left-1.5 rounded-md bg-black/70 px-1.5 py-0.5 text-[10px] font-semibold text-white">
            {code}
          </span>
        )}
      </div>

      <div className="flex min-w-0 flex-1 flex-col justify-between gap-2">
        <div className="min-w-0">
          <p className="text-xs font-medium uppercase tracking-wide text-white/55">
            {t("upNext.label")}
          </p>
          <p className="truncate text-sm font-semibold text-white" title={nextUp.title}>
            {nextUp.title}
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            // Foco automático intencionado: el overlay aparece al final
            // del episodio y queremos que Enter confirme "Reproducir
            // ahora" sin tocar el ratón. Test cubre este orden.
            autoFocus
            onClick={onPlayNow}
            className="flex flex-1 items-center justify-center gap-2 rounded-full bg-accent px-3 py-1.5 text-sm font-semibold text-white transition-colors hover:bg-accent/90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-neutral-900 cursor-pointer"
          >
            <svg className="size-3.5" viewBox="0 0 24 24" fill="currentColor">
              <path d="M8 5v14l11-7z" />
            </svg>
            {t("upNext.playIn", { seconds })}
          </button>

          <button
            type="button"
            onClick={onCancel}
            className="flex size-8 items-center justify-center rounded-full bg-white/10 text-white/80 transition-colors hover:bg-white/20 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent cursor-pointer"
            aria-label={t("upNext.cancel")}
            title={t("upNext.cancel")}
          >
            <svg className="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2}>
              <path strokeLinecap="round" strokeLinejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>

        {/* Slim progress bar at the bottom of the card mirrors the
            countdown so the user can tell "how soon" at a glance. */}
        <div
          className="h-1 overflow-hidden rounded-full bg-white/15"
          role="progressbar"
          aria-valuenow={Math.round(progress * 100)}
          aria-valuemin={0}
          aria-valuemax={100}
        >
          <div
            className="h-full bg-accent transition-[width] duration-100 ease-linear"
            style={{ width: `${progress * 100}%` }}
          />
        </div>
      </div>
    </div>
  );
};

export { UpNextOverlay };
