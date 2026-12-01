import { memo, useRef, useState, type FC } from "react";
import { useTranslation } from "react-i18next";
import type { TrickplayManifest } from "@/hooks/useTrickplay";
import { formatTime } from "./formatTime";

export interface ChapterMarker {
  startSeconds: number;
  title: string;
}

export interface TrickplayProps {
  manifest: TrickplayManifest;
  spriteURL: string;
}

interface SeekBarProps {
  currentTime: number;
  duration: number;
  buffered: number;
  chapters?: ChapterMarker[];
  trickplay?: TrickplayProps;
  onSeek: (time: number) => void;
}

/** Barra de progreso con capítulos y miniaturas al pasar el ratón. */
export const SeekBar: FC<SeekBarProps> = memo(({ currentTime, duration, buffered, chapters, trickplay, onSeek }) => {
  const { t } = useTranslation();

  // Mientras se arrastra, la barra muestra el valor local y solo salta al
  // soltar. Antes cada valor intermedio era un seek y en el servidor un
  // reinicio de ffmpeg detrás de otro.
  const [dragValue, setDragValue] = useState<number | null>(null);
  const isDraggingRef = useRef(false);

  const displayedTime = dragValue ?? currentTime;
  const progress = duration > 0 ? (displayedTime / duration) * 100 : 0;
  const bufferedPercent = duration > 0 ? (buffered / duration) * 100 : 0;

  const trackRef = useRef<HTMLDivElement | null>(null);
  const [hover, setHover] = useState<{ time: number; x: number; width: number } | null>(null);
  const [hoveredChapter, setHoveredChapter] = useState<number | null>(null);

  const handleMouseMove = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!trickplay || duration <= 0) return;
    const rect = trackRef.current?.getBoundingClientRect();
    if (!rect || rect.width <= 0) return;
    const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
    setHover({ time: ratio * duration, x: e.clientX - rect.left, width: rect.width });
  };

  const commitPending = () => {
    isDraggingRef.current = false;
    setDragValue((current) => {
      if (current != null) onSeek(current);
      return null;
    });
  };

  const chapterTitle = (i: number) => chapters?.[i]?.title || `Chapter ${i + 1}`;
  const visibleChapter = duration > 0 && hoveredChapter != null ? chapters?.[hoveredChapter] : undefined;

  return (
    <div
      ref={trackRef}
      className="group/seek relative flex h-6 flex-1 cursor-pointer items-center"
      onMouseMove={handleMouseMove}
      onMouseLeave={() => {
        setHover(null);
        setHoveredChapter(null);
      }}
    >
      {trickplay && hover && <TrickplayTooltip {...trickplay} {...hover} />}

      <input
        type="range"
        min={0}
        max={duration || 1}
        step={0.1}
        value={displayedTime}
        onPointerDown={() => {
          isDraggingRef.current = true;
        }}
        onPointerUp={commitPending}
        onPointerCancel={commitPending}
        onChange={(e) => {
          const v = Number(e.target.value);
          // Con teclado no hay pointerup: se salta al momento.
          if (isDraggingRef.current) setDragValue(v);
          else onSeek(v);
        }}
        className="absolute inset-0 z-10 size-full cursor-pointer opacity-0"
        aria-label={t("playerControls.seek")}
      />
      <div className="relative h-1 w-full rounded-full bg-white/20 transition-all duration-150 group-hover/seek:h-1.5">
        <div className="absolute inset-y-0 left-0 rounded-full bg-white/30" style={{ width: `${bufferedPercent}%` }} />
        <div className="absolute inset-y-0 left-0 rounded-full bg-accent" style={{ width: `${progress}%` }} />
        {duration > 0 &&
          chapters?.map((c, i) => {
            if (c.startSeconds <= 0 || c.startSeconds >= duration) return null;
            return (
              <div
                key={`chapter-${c.startSeconds}-${c.title ?? ""}`}
                className="pointer-events-auto absolute top-1/2 h-3 w-1 -translate-x-1/2 -translate-y-1/2 cursor-pointer"
                style={{ left: `${(c.startSeconds / duration) * 100}%` }}
                onMouseEnter={() => setHoveredChapter(i)}
                onMouseLeave={() => setHoveredChapter((cur) => (cur === i ? null : cur))}
                aria-label={chapterTitle(i)}
              >
                <div
                  className={[
                    "absolute left-1/2 top-1/2 h-2 w-0.5 -translate-x-1/2 -translate-y-1/2 transition-all duration-150",
                    hoveredChapter === i ? "h-3 w-[3px] bg-white" : "bg-white/80",
                  ].join(" ")}
                />
              </div>
            );
          })}
        {visibleChapter && (
          <ChapterTooltip
            title={chapterTitle(hoveredChapter!)}
            time={visibleChapter.startSeconds}
            leftPercent={(visibleChapter.startSeconds / duration) * 100}
          />
        )}
        <div
          className="absolute top-1/2 size-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-accent opacity-0 transition-opacity duration-150 group-hover/seek:opacity-100"
          style={{ left: `${progress}%` }}
        />
      </div>
    </div>
  );
});

SeekBar.displayName = "SeekBar";

const TrickplayTooltip: FC<TrickplayProps & { time: number; x: number; width: number }> = ({
  manifest,
  spriteURL,
  time,
  x,
  width,
}) => {
  const idx = Math.min(manifest.total - 1, Math.max(0, Math.floor(time / Math.max(1, manifest.interval_sec))));
  const col = idx % manifest.columns;
  const row = Math.floor(idx / manifest.columns);
  const tw = manifest.thumb_width;
  const th = manifest.thumb_height;
  // Centrada en el cursor sin salirse de la barra.
  const left = Math.max(8, Math.min(x - tw / 2, width - tw - 8));

  return (
    <div
      className="pointer-events-none absolute bottom-full mb-3 flex flex-col items-center"
      style={{ left, width: tw }}
      aria-hidden="true"
    >
      <div
        className="overflow-hidden rounded-[--radius-md] border border-border bg-black shadow-lg shadow-black/50"
        style={{
          width: tw,
          height: th,
          backgroundImage: `url(${spriteURL})`,
          backgroundPosition: `-${col * tw}px -${row * th}px`,
          backgroundSize: `${manifest.columns * tw}px ${manifest.rows * th}px`,
          backgroundRepeat: "no-repeat",
        }}
      />
      <span className="mt-1 rounded bg-black/80 px-1.5 py-0.5 text-[11px] font-medium tabular-nums text-white">
        {formatTime(time)}
      </span>
    </div>
  );
};

const ChapterTooltip: FC<{ title: string; time: number; leftPercent: number }> = ({ title, time, leftPercent }) => (
  <div
    className="pointer-events-none absolute bottom-full z-20 mb-3 -translate-x-1/2"
    style={{ left: `clamp(70px, ${leftPercent}%, calc(100% - 70px))` }}
    aria-hidden="true"
  >
    <div className="flex flex-col items-center gap-0.5 rounded-md border border-border/70 bg-black/85 px-2.5 py-1.5 shadow-lg shadow-black/50 backdrop-blur-sm">
      <span className="max-w-[220px] truncate whitespace-nowrap text-xs font-semibold text-white">{title}</span>
      <span className="text-[10px] font-medium tabular-nums text-white/70">{formatTime(time)}</span>
    </div>
  </div>
);
