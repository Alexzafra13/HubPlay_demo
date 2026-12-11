import { memo, useRef, useState } from "react";
import type { FC } from "react";
import { useTranslation } from "react-i18next";
import type { TrickplayManifest } from "@/hooks/useTrickplay";
import type { ChapterMarker, TrickplayProps } from "./playerControlsTypes";
import { SeekGlass } from "./SeekGlass";

export const SeekBar: FC<{
  currentTime: number;
  duration: number;
  buffered: number;
  chapters?: ChapterMarker[];
  trickplay?: TrickplayProps;
  onSeek: (time: number) => void;
  /** Ocultos los controles, no se repinta (ver `sameWhileHidden`). */
  visible?: boolean;
}> = memo(({ currentTime, duration, buffered, chapters, trickplay, onSeek }) => {
  const { t } = useTranslation();

  // While the user is actively dragging or click-positioning the seek
  // input, we ignore `currentTime` from the video element so the thumb
  // doesn't snap back when an in-flight `timeupdate` lands during the
  // 1-2 s window ffmpeg needs to produce the first segment after a
  // restart. The pending value is committed exactly once on pointerup
  // (or, for keyboard arrows, immediately — see onChange below).
  //
  // This is the Plex/YouTube pattern: mid-drag is a local-only echo,
  // commit happens at end of interaction. Without it React's onChange
  // fires multiple times per drag (one per intermediate value) and
  // each one was forwarding to `video.currentTime = X` → ffmpeg
  // restart → cascade. The doc captured this on 2026-05-07 as the
  // "+366-segment" cadence in server logs for one user click.
  const [dragValue, setDragValue] = useState<number | null>(null);
  const isDraggingRef = useRef(false);
  // Solo para el dibujo: el tirador se hace lente mientras se arrastra.
  const [pressed, setPressed] = useState(false);

  const displayedTime = dragValue ?? currentTime;
  const progress = duration > 0 ? (displayedTime / duration) * 100 : 0;
  const bufferedPercent = duration > 0 ? (buffered / duration) * 100 : 0;

  // Hover state for the trickplay preview tooltip. The two pieces:
  // the time at the cursor (formatted) and the X position of the
  // tooltip clamped to stay inside the bar. We track them on the
  // container `<div>`'s mouse events and render an absolutely-
  // positioned preview above the bar when both are populated.
  const trackRef = useRef<HTMLDivElement | null>(null);
  const [hoverTime, setHoverTime] = useState<number | null>(null);
  const [hoverX, setHoverX] = useState(0);
  const [trackWidth, setTrackWidth] = useState(0);

  // Chapter-tick hover state, separate from the trickplay-cursor
  // tracking above. Only the index is needed because the marker
  // owns its own X position via the absolute `left` percentage.
  const [hoveredChapter, setHoveredChapter] = useState<number | null>(null);

  const handleMouseMove = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!trickplay || duration <= 0) return;
    const rect = trackRef.current?.getBoundingClientRect();
    if (!rect || rect.width <= 0) return;
    const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    setHoverTime(ratio * duration);
    setHoverX(e.clientX - rect.left);
    setTrackWidth(rect.width);
  };

  const handleMouseLeave = () => {
    setHoverTime(null);
    setHoveredChapter(null);
  };

  // Commit the pending drag value. Capturing logic here so pointerup
  // and pointercancel both end the interaction cleanly.
  const commitPending = () => {
    isDraggingRef.current = false;
    setPressed(false);
    setDragValue((current) => {
      if (current != null) {
        onSeek(current);
      }
      return null;
    });
  };

  return (
    <div
      ref={trackRef}
      className="group/seek relative flex-1 flex items-center h-6 cursor-pointer"
      onMouseMove={handleMouseMove}
      onMouseLeave={handleMouseLeave}
    >
      {trickplay && hoverTime != null && (
        <TrickplayTooltip
          manifest={trickplay.manifest}
          spriteURL={trickplay.spriteURL}
          time={hoverTime}
          cursorX={hoverX}
          trackWidth={trackWidth}
        />
      )}

      <input
        type="range"
        min={0}
        max={duration || 1}
        step={0.1}
        value={displayedTime}
        onPointerDown={() => {
          isDraggingRef.current = true;
          setPressed(true);
        }}
        onPointerUp={commitPending}
        onPointerCancel={commitPending}
        onChange={(e) => {
          const v = Number(e.target.value);
          if (isDraggingRef.current) {
            setDragValue(v);
          } else {
            onSeek(v);
          }
        }}
        className="absolute inset-0 size-full opacity-0 cursor-pointer z-10"
        aria-label={t("playerControls.seek")}
      />
      <SeekGlass fraction={progress / 100} buffered={bufferedPercent / 100} pressed={pressed} />
      {/* Marcas de capítulo sobre la barra de cristal. */}
      <div className="relative w-full h-1.5">
        {duration > 0 && chapters?.map((c, i) => {
          if (c.startSeconds <= 0 || c.startSeconds >= duration) return null;
          const left = (c.startSeconds / duration) * 100;
          return (
            // startSeconds + title da una key única por capítulo
            // estable aunque el array se reordene.
            <div
              key={`chapter-${c.startSeconds}-${c.title ?? ""}`}
              className="absolute top-1/2 -translate-y-1/2 -translate-x-1/2 h-3 w-1 cursor-pointer pointer-events-auto"
              style={{ left: `${left}%` }}
              onMouseEnter={() => setHoveredChapter(i)}
              onMouseLeave={() => setHoveredChapter((cur) => (cur === i ? null : cur))}
              aria-label={c.title || `Chapter ${i + 1}`}
            >
              <div
                className={[
                  "absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 h-2 w-0.5 transition-all duration-150",
                  hoveredChapter === i
                    ? "bg-white h-3 w-[3px]"
                    : "bg-white/80",
                ].join(" ")}
              />
            </div>
          );
        })}
        {duration > 0 && hoveredChapter != null && chapters?.[hoveredChapter] && (
          <ChapterTooltip
            title={chapters[hoveredChapter].title || `Chapter ${hoveredChapter + 1}`}
            time={chapters[hoveredChapter].startSeconds}
            leftPercent={(chapters[hoveredChapter].startSeconds / duration) * 100}
          />
        )}
      </div>
    </div>
  );
}, sameWhileHidden);

SeekBar.displayName = "SeekBar";

// Con los controles ocultos (opacidad 0) la barra no se vuelve a pintar en
// cada `timeupdate`: el cristal costaba CPU sin que nadie lo viera. Al
// volver a verse se pinta con el tiempo actual.
// Visibles, la comparación de siempre de `memo`.
function sameWhileHidden<P extends { visible?: boolean }>(prev: P, next: P) {
  if (prev.visible === false && next.visible === false) return true;
  const keys = Object.keys(next) as (keyof P)[];
  return keys.length === Object.keys(prev).length && keys.every((k) => Object.is(prev[k], next[k]));
}

// ─── Trickplay tooltip ─────────────────────────────────────────────────────

const TrickplayTooltip: FC<{
  manifest: TrickplayManifest;
  spriteURL: string;
  time: number;
  cursorX: number;
  trackWidth: number;
}> = ({ manifest, spriteURL, time, cursorX, trackWidth }) => {
  const idx = Math.min(
    manifest.total - 1,
    Math.max(0, Math.floor(time / Math.max(1, manifest.interval_sec))),
  );
  const col = idx % manifest.columns;
  const row = Math.floor(idx / manifest.columns);
  const tw = manifest.thumb_width;
  const th = manifest.thumb_height;

  const half = tw / 2;
  let left = cursorX - half;
  if (left < 8) left = 8;
  if (left + tw > trackWidth - 8) left = trackWidth - tw - 8;

  return (
    <div
      className="absolute bottom-full mb-3 pointer-events-none flex flex-col items-center"
      style={{ left, width: tw }}
      aria-hidden="true"
    >
      <div
        className="rounded-(--radius-md) border border-border shadow-lg shadow-black/50 overflow-hidden bg-black"
        style={{
          width: tw,
          height: th,
          backgroundImage: `url(${spriteURL})`,
          backgroundPosition: `-${col * tw}px -${row * th}px`,
          backgroundSize: `${manifest.columns * tw}px ${manifest.rows * th}px`,
          backgroundRepeat: "no-repeat",
        }}
      />
      <span className="mt-1 px-1.5 py-0.5 rounded bg-black/80 text-[11px] font-medium text-white tabular-nums">
        {formatHMS(time)}
      </span>
    </div>
  );
};

const ChapterTooltip: FC<{
  title: string;
  time: number;
  leftPercent: number;
}> = ({ title, time, leftPercent }) => (
  <div
    className="absolute bottom-full mb-3 pointer-events-none -translate-x-1/2 z-20"
    style={{
      left: `clamp(70px, ${leftPercent}%, calc(100% - 70px))`,
    }}
    aria-hidden="true"
  >
    <div className="flex flex-col items-center gap-0.5 rounded-md border border-border/70 bg-black/85 px-2.5 py-1.5 shadow-lg shadow-black/50 backdrop-blur-sm">
      <span className="text-xs font-semibold text-white whitespace-nowrap max-w-[220px] truncate">
        {title}
      </span>
      <span className="text-[10px] font-medium text-white/70 tabular-nums">
        {formatHMS(time)}
      </span>
    </div>
  </div>
);

function formatHMS(s: number): string {
  if (!isFinite(s) || s < 0) return "0:00";
  const total = Math.floor(s);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const sec = total % 60;
  const pad = (n: number) => n.toString().padStart(2, "0");
  return h > 0 ? `${h}:${pad(m)}:${pad(sec)}` : `${m}:${pad(sec)}`;
}

// ─── Track button (click-to-open, mobile sheet / desktop popover) ────────────
