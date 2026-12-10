import { useEffect, useRef, useState } from "react";
import type { FC, ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { useIsMobile } from "@/hooks/useIsMobile";
import { BottomSheet, SheetRow, SheetSection } from "./BottomSheet";
import { SettingsIcon } from "./icons";
import type { QualityLevel } from "./playerControlsTypes";

// Playback-rate ladder. Hard-coded ladder (matches Plex / YouTube)
// because three-quarter / one-and-a-third increments confuse more
// than they help, and exposing arbitrary values via a slider on
// touch is fiddly. Stored as numbers so the parent can multiply
// directly onto `video.playbackRate` without parsing.
const PLAYBACK_RATES: ReadonlyArray<{ value: number; label: string }> = [
  { value: 0.5, label: "0.5×" },
  { value: 0.75, label: "0.75×" },
  { value: 1.0, label: "1×" },
  { value: 1.25, label: "1.25×" },
  { value: 1.5, label: "1.5×" },
  { value: 2.0, label: "2×" },
];

// useClickAway: closes a popover when the user mousedowns outside the
// referenced element. Bound at document level so a click on the
// video / backdrop / a sibling control all dismiss the popover. The
// caller passes a ref + a setter and (optionally) an `enabled` gate
// to avoid binding listeners when the popover is closed.
function useClickAway(
  ref: React.RefObject<HTMLElement | null>,
  onAway: () => void,
  enabled: boolean,
) {
  useEffect(() => {
    if (!enabled) return;
    const handler = (e: MouseEvent) => {
      const el = ref.current;
      if (!el) return;
      if (!el.contains(e.target as Node)) onAway();
    };
    // mousedown (not click) so a fresh click on another menu button
    // closes us BEFORE that button's click toggles its own open state.
    document.addEventListener("mousedown", handler);
    return () => document.removeEventListener("mousedown", handler);
  }, [ref, onAway, enabled]);
}

// ─── Seek bar ────────────────────────────────────────────────────────────────

export interface TrackOption {
  id: number;
  label: string;
  sublabel?: string;
}

export interface TrackButtonProps {
  /** Aria label + sheet/popover title. */
  label: string;
  /** Active method tint. Optional — when set, the button tints
   *  background/border to surface direct-play vs transcode at a glance
   *  (used by the Ajustes button). */
  tint?: "success" | "warning";
  icon: FC;
  options: TrackOption[];
  currentId: number;
  /** When set, the picker renders a leading "off" / "auto" row mapped
   *  to id = -1. */
  offLabel?: string;
  onSelect: (id: number) => void;
  /** Optional extra row appended at the end of the list (used by the
   *  Subtitles picker to surface "Search online"). */
  extra?: ReactNode;
  /** When true, the button is disabled (e.g. quality picker with one
   *  rung). The wrapping caller is responsible for the conditional. */
  disabled?: boolean;
  /** Optional text label rendered next to the icon — used on the
   *  Settings button (desktop) to show "1080p" / "Auto" etc. at a
   *  glance. Hidden on mobile via responsive class to save space. */
  textLabel?: string;
  /** Reports open/close to the parent so it can pin the controls
   *  overlay visible while the picker is up. */
  onOpenChange?: (open: boolean) => void;
}

export const TrackButton: FC<TrackButtonProps> = ({
  label,
  tint,
  icon: Icon,
  options,
  currentId,
  offLabel,
  onSelect,
  extra,
  disabled,
  textLabel,
  onOpenChange,
}) => {
  const [open, setOpenState] = useState(false);
  const setOpen = (next: boolean | ((v: boolean) => boolean)) => {
    setOpenState((v) => {
      const resolved = typeof next === "function" ? next(v) : next;
      onOpenChange?.(resolved);
      return resolved;
    });
  };
  const isMobile = useIsMobile();
  const wrapperRef = useRef<HTMLDivElement | null>(null);
  useClickAway(wrapperRef, () => setOpen(false), open && !isMobile);

  const tintClass = (() => {
    if (!tint) return "text-white/80 hover:text-white hover:bg-white/10";
    if (tint === "success") {
      return "text-success hover:text-success hover:bg-success/15 ring-1 ring-success/40";
    }
    return "text-warning hover:text-warning hover:bg-warning/15 ring-1 ring-warning/40";
  })();

  const handleSelect = (id: number) => {
    onSelect(id);
    setOpen(false);
  };

  const Btn = (
    <button
      type="button"
      onClick={(e) => {
        e.stopPropagation();
        if (!disabled) setOpen((v) => !v);
      }}
      disabled={disabled}
      className={[
        // Bigger hit target on mobile (~44 px effective) so the bar
        // doesn't feel like a desktop-port. Desktop keeps the compact
        // 28-px footprint to leave room for the volume slider next to
        // it on hover.
        "inline-flex items-center gap-1.5 rounded-(--radius-sm) p-2 sm:p-1.5 transition-colors cursor-pointer",
        disabled ? "opacity-40 cursor-not-allowed" : tintClass,
      ].join(" ")}
      aria-label={label}
      aria-haspopup="menu"
      aria-expanded={open}
    >
      <Icon />
      {textLabel && (
        <span className="hidden sm:inline text-xs font-semibold tabular-nums">
          {textLabel}
        </span>
      )}
    </button>
  );

  // Mobile: native bottom sheet. Animated, fills width, scrolls.
  if (isMobile) {
    return (
      <div ref={wrapperRef} className="relative">
        {Btn}
        <BottomSheet open={open} title={label} onClose={() => setOpen(false)}>
          <SheetSection>
            {offLabel && (
              <SheetRow
                selected={currentId === -1}
                label={offLabel}
                onClick={() => handleSelect(-1)}
              />
            )}
            {options.map((opt) => (
              <SheetRow
                key={opt.id}
                selected={currentId === opt.id}
                label={opt.label}
                sublabel={opt.sublabel}
                onClick={() => handleSelect(opt.id)}
              />
            ))}
            {extra}
          </SheetSection>
        </BottomSheet>
      </div>
    );
  }

  // Desktop: click-to-open popover (replaces the old hover dropdown
  // so the menu doesn't disappear when the cursor leaves it).
  return (
    <div ref={wrapperRef} className="relative">
      {Btn}
      {open && (
        <div className="absolute bottom-full right-0 mb-2 z-30 min-w-[200px] max-w-[calc(100vw-1.5rem)]">
          <div className="bg-bg-card/95 backdrop-blur-md border border-border rounded-(--radius-md) shadow-xl py-1">
            <div className="px-3 py-1.5 text-xs font-medium text-text-muted uppercase tracking-wide">
              {label}
            </div>
            {offLabel && (
              <button
                type="button"
                onClick={() => handleSelect(-1)}
                className={[
                  "w-full text-left px-3 py-1.5 text-sm transition-colors cursor-pointer",
                  currentId === -1
                    ? "text-accent bg-accent/10"
                    : "text-text-primary hover:bg-bg-elevated",
                ].join(" ")}
              >
                {offLabel}
              </button>
            )}
            {options.map((opt) => (
              <button
                key={opt.id}
                type="button"
                onClick={() => handleSelect(opt.id)}
                className={[
                  "w-full text-left px-3 py-1.5 text-sm transition-colors cursor-pointer",
                  currentId === opt.id
                    ? "text-accent bg-accent/10"
                    : "text-text-primary hover:bg-bg-elevated",
                ].join(" ")}
              >
                <div className="truncate">{opt.label}</div>
                {opt.sublabel && (
                  <div className="text-xs text-text-muted truncate">{opt.sublabel}</div>
                )}
              </button>
            ))}
            {extra && <div className="border-t border-border/60 mt-1">{extra}</div>}
          </div>
        </div>
      )}
    </div>
  );
};

// ─── Settings button (Ajustes: Velocidad + Calidad) ──────────────────────────

export interface SettingsButtonProps {
  qualityLevels: QualityLevel[];
  currentQuality: number;
  onQualityChange?: (id: number) => void;
  playbackRate: number;
  onPlaybackRateChange?: (rate: number) => void;
  playbackMethod?: "direct_play" | "direct_stream" | "transcode";
  transcodeProfileLabel?: string;
  onOpenChange?: (open: boolean) => void;
}

export const SettingsButton: FC<SettingsButtonProps> = ({
  qualityLevels,
  currentQuality,
  onQualityChange,
  playbackRate,
  onPlaybackRateChange,
  playbackMethod,
  transcodeProfileLabel,
  onOpenChange,
}) => {
  const { t } = useTranslation();
  const [open, setOpenState] = useState(false);
  const setOpen = (next: boolean | ((v: boolean) => boolean)) => {
    setOpenState((v) => {
      const resolved = typeof next === "function" ? next(v) : next;
      onOpenChange?.(resolved);
      return resolved;
    });
  };
  const isMobile = useIsMobile();
  const wrapperRef = useRef<HTMLDivElement | null>(null);
  useClickAway(wrapperRef, () => setOpen(false), open && !isMobile);

  // Tint reflects the active playback method. Green = direct path
  // (no CPU cost on the server), amber = transcoding session. The
  // tint replaces the old STREAM-DIRECTO pill in the top bar — same
  // information, fewer UI elements, lives on the button that already
  // owns the quality picker.
  const tint: "success" | "warning" | undefined = (() => {
    if (!playbackMethod) return undefined;
    return playbackMethod === "transcode" ? "warning" : "success";
  })();

  const tintClass = (() => {
    if (!tint) return "text-white/80 hover:text-white hover:bg-white/10";
    if (tint === "success") {
      return "text-success hover:text-success hover:bg-success/15 ring-1 ring-success/40";
    }
    return "text-warning hover:text-warning hover:bg-warning/15 ring-1 ring-warning/40";
  })();

  // Desktop label next to the gear — gives the user a "Plex Convert·1080p"
  // feel without opening anything. Hidden on mobile (no room).
  const methodLabel = (() => {
    if (!playbackMethod) return undefined;
    switch (playbackMethod) {
      case "direct_play":
        return t("playerControls.method.directPlay");
      case "direct_stream":
        return t("playerControls.method.directStream");
      case "transcode":
        return transcodeProfileLabel
          ? t("playerControls.method.transcodeWithProfile", { profile: transcodeProfileLabel })
          : t("playerControls.method.transcode");
    }
  })();

  const hasQualityLadder = qualityLevels.length > 1 && !!onQualityChange;

  const Btn = (
    <button
      type="button"
      onClick={(e) => {
        e.stopPropagation();
        setOpen((v) => !v);
      }}
      className={[
        "inline-flex items-center gap-1.5 rounded-(--radius-sm) p-2 sm:p-1.5 transition-colors cursor-pointer",
        tintClass,
      ].join(" ")}
      aria-label={t("playerControls.settings")}
      aria-haspopup="menu"
      aria-expanded={open}
    >
      <SettingsIcon />
      {methodLabel && (
        <span className="hidden sm:inline text-xs font-semibold uppercase tracking-wider">
          {methodLabel}
        </span>
      )}
    </button>
  );

  const QualitySection = (
    <SheetSection title={t("playerControls.quality")}>
      {hasQualityLadder ? (
        <>
          <SheetRow
            selected={currentQuality === -1}
            label={t("playerControls.qualityAuto")}
            onClick={() => {
              onQualityChange?.(-1);
              setOpen(false);
            }}
          />
          {qualityLevels.map((l) => (
            <SheetRow
              key={l.id}
              selected={currentQuality === l.id}
              label={l.label}
              onClick={() => {
                onQualityChange?.(l.id);
                setOpen(false);
              }}
            />
          ))}
        </>
      ) : (
        <div className="px-3 py-2 text-xs text-text-muted">
          {playbackMethod === "transcode"
            ? t("playerControls.qualitySingleRung")
            : t("playerControls.qualityNotApplicable")}
        </div>
      )}
    </SheetSection>
  );

  const SpeedSection = onPlaybackRateChange ? (
    <SheetSection title={t("playerControls.playbackRate")}>
      {PLAYBACK_RATES.map((r) => (
        <SheetRow
          key={r.value}
          selected={Math.abs(playbackRate - r.value) < 0.01}
          label={r.label}
          onClick={() => {
            onPlaybackRateChange(r.value);
            setOpen(false);
          }}
        />
      ))}
    </SheetSection>
  ) : null;

  if (isMobile) {
    return (
      <div ref={wrapperRef} className="relative">
        {Btn}
        <BottomSheet
          open={open}
          title={t("playerControls.settings")}
          onClose={() => setOpen(false)}
        >
          {methodLabel && (
            <div
              className={[
                "mx-3 my-2 rounded-(--radius-md) border px-3 py-2 text-xs font-medium",
                tint === "warning"
                  ? "border-warning/40 bg-warning/10 text-warning"
                  : "border-success/40 bg-success/10 text-success",
              ].join(" ")}
            >
              {methodLabel}
            </div>
          )}
          {SpeedSection}
          {QualitySection}
        </BottomSheet>
      </div>
    );
  }

  return (
    <div ref={wrapperRef} className="relative">
      {Btn}
      {open && (
        <div className="absolute bottom-full right-0 mb-2 z-30 min-w-[240px] max-w-[calc(100vw-1.5rem)]">
          <div className="bg-bg-card/95 backdrop-blur-md border border-border rounded-(--radius-md) shadow-xl py-2 px-1">
            {methodLabel && (
              <div
                className={[
                  "mx-2 mb-2 rounded-(--radius-sm) border px-2.5 py-1.5 text-[11px] font-semibold uppercase tracking-wider",
                  tint === "warning"
                    ? "border-warning/40 bg-warning/10 text-warning"
                    : "border-success/40 bg-success/10 text-success",
                ].join(" ")}
              >
                {methodLabel}
              </div>
            )}
            {SpeedSection}
            {QualitySection}
          </div>
        </div>
      )}
    </div>
  );
};

// ─── Volume control ─────────────────────────────────────────────────────────
