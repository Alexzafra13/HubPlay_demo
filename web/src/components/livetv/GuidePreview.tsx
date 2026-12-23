import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Heart, Play } from "lucide-react";
import type { Channel, EPGProgram } from "@/api/types";
import { useNowTick } from "@/hooks/useNowTick";
import { ChannelLogo } from "./ChannelLogo";
import { StreamPreview } from "./StreamPreview";
import { fmtTime, getNowPlaying } from "./epgHelpers";
import { useGuideFocus, type GuideFocusTarget } from "./guideFocus";
import { channelNumber } from "./channelNumber";
import { useGuideNow, type Guide } from "./useGuide";

// Ficha de la guía en PC: enseña el programa bajo el ratón (o el elegido)
// sin cargar nada; el vídeo solo es del canal elegido, no del señalado,
// para no abrir un stream por cada celda que se cruza.

const PREVIEW_DELAY_MS = 800;

export function GuidePreview({
  fallback,
  scheduleByChannel,
  allowVideo,
  onPlay,
  isFavorite,
  onToggleFavorite,
}: {
  /** Lo que se enseña sin nada señalado ni elegido. */
  fallback: GuideFocusTarget | null;
  /** La guía que ya se tiene (HubPlay TV). */
  scheduleByChannel?: Guide;
  /** Falso si el canal ya suena en el mini reproductor. */
  allowVideo: boolean;
  onPlay: (channel: Channel) => void;
  isFavorite: (channelId: string) => boolean;
  onToggleFavorite: (channelId: string) => void;
}) {
  const { t } = useTranslation();
  const hovered = useGuideFocus((s) => s.hovered);
  const pinned = useGuideFocus((s) => s.pinned);
  const now = useNowTick(30_000);
  const shown = hovered ?? pinned ?? fallback;
  // Un canal señalado sin programa: lo que echa ahora.
  const guide = useGuideNow(shown && !shown.program ? [shown.channel.id] : [], { known: scheduleByChannel });
  const videoChannel = (pinned ?? fallback)?.channel ?? null;

  const [armed, setArmed] = useState(false);
  useEffect(() => {
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const id = window.setTimeout(() => setArmed(true), PREVIEW_DELAY_MS);
    return () => window.clearTimeout(id);
  }, []);

  if (!shown) return null;
  const { channel } = shown;
  const program = shown.program ?? getNowPlaying(guide[channel.id]);
  const status = program ? programStatus(program, now) : null;
  const fav = isFavorite(channel.id);

  return (
    <section
      aria-live="polite"
      aria-label={t("liveTV.guidePreview", { defaultValue: "Programa seleccionado" })}
      className="relative grid h-[248px] grid-cols-[440px_1fr] overflow-hidden rounded-[22px] bg-[#0c1015] ring-1 ring-white/[0.08]"
    >
      {/* Vídeo o fondo con el color del canal */}
      <button
        type="button"
        onClick={() => videoChannel && onPlay(videoChannel)}
        aria-label={`${t("liveTV.play", { defaultValue: "Reproducir" })} ${videoChannel?.name ?? ""}`}
        className="group relative h-full overflow-hidden outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-inset"
        style={{
          background: videoChannel
            ? `radial-gradient(circle at 25% 20%, ${videoChannel.logo_bg}aa 0%, transparent 60%), radial-gradient(circle at 80% 90%, ${videoChannel.logo_bg}55 0%, transparent 65%), #0c1015`
            : undefined,
        }}
      >
        {videoChannel && armed && allowVideo && videoChannel.stream_url && (
          <StreamPreview key={videoChannel.id} streamUrl={videoChannel.stream_url} />
        )}
        <span className="pointer-events-none absolute inset-0 bg-gradient-to-r from-transparent via-transparent to-[#0c1015]" />
        <span className="pointer-events-none absolute top-3 left-3 rounded-full bg-black/55 px-2.5 py-1 text-[11.5px] font-medium text-white backdrop-blur-md">
          {videoChannel && channelNumber(videoChannel)} · {videoChannel?.name}
        </span>
        <span className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <span className="flex size-14 items-center justify-center rounded-full bg-black/40 text-white ring-1 ring-white/25 backdrop-blur-md transition group-hover:scale-110 group-hover:bg-accent/85">
            <Play className="ml-0.5 size-6 fill-current" />
          </span>
        </span>
      </button>

      {/* Ficha */}
      <div className="flex min-w-0 flex-col justify-center gap-2 px-7 py-5">
        <div className="flex items-center gap-2.5 text-[13px] text-white/70">
          <ChannelLogo
            logoUrl={channel.logo_url}
            initials={channel.logo_initials}
            bg={channel.logo_bg}
            fg={channel.logo_fg}
            name={channel.name}
            className="size-7 rounded-lg ring-1 ring-white/10"
            textClassName="text-[9px] font-bold"
          />
          <span className="font-mono tabular-nums text-white/45">{channelNumber(channel)}</span>
          <span className="truncate font-semibold text-white/85">{channel.name}</span>
        </div>

        <h2 className="truncate text-[26px] leading-tight font-semibold text-white">
          {program?.title ?? t("liveTV.noEPG", { defaultValue: "Sin guía disponible" })}
        </h2>

        {program && status && (
          <div className="flex items-center gap-3 text-[13px] tabular-nums">
            {status.kind === "live" ? (
              <span className="inline-flex items-center gap-1.5 rounded-full bg-tv-live/15 px-2.5 py-0.5 text-[11px] font-bold tracking-wide text-tv-live-soft uppercase">
                <span aria-hidden className="size-1.5 rounded-full bg-tv-live" />
                {t("liveTV.liveBadge", { defaultValue: "En directo" })}
              </span>
            ) : null}
            <span className="text-white/60">
              {fmtTime(status.start)} – {fmtTime(status.end)}
            </span>
            <span className="text-white/45">{statusText(status, now, t)}</span>
            {status.kind === "live" && (
              <span className="h-1 w-40 overflow-hidden rounded-full bg-white/10">
                <span className="block h-full rounded-full bg-accent" style={{ width: `${status.progress * 100}%` }} />
              </span>
            )}
          </div>
        )}

        {program?.description && (
          <p className="line-clamp-2 max-w-3xl text-[13.5px] leading-relaxed text-white/60">{program.description}</p>
        )}

        <div className="mt-1 flex items-center gap-2">
          <button
            type="button"
            onClick={() => onPlay(channel)}
            className="inline-flex h-9 items-center gap-2 rounded-full bg-accent px-4 text-[13px] font-semibold text-white transition hover:bg-accent-hover"
          >
            <Play className="size-3.5 fill-current" />
            {status?.kind === "live" || !program
              ? t("liveTV.watchNow", { defaultValue: "Ver ahora" })
              : t("liveTV.watchChannel", { defaultValue: "Ver el canal" })}
          </button>
          <button
            type="button"
            aria-pressed={fav}
            onClick={() => onToggleFavorite(channel.id)}
            aria-label={
              fav
                ? t("liveTV.removeFromFavorites", { defaultValue: "Quitar de favoritos" })
                : t("liveTV.addToFavorites", { defaultValue: "Añadir a favoritos" })
            }
            className={`inline-flex size-9 items-center justify-center rounded-full ring-1 ring-white/15 transition-colors ring-inset hover:bg-white/10 ${fav ? "text-tv-live-soft" : "text-white/70"}`}
          >
            <Heart className={`size-4 ${fav ? "fill-current" : ""}`} />
          </button>
        </div>
      </div>
    </section>
  );
}

interface Status {
  kind: "live" | "past" | "future";
  start: number;
  end: number;
  progress: number;
}

function programStatus(p: EPGProgram, now: number): Status {
  const start = new Date(p.start_time).getTime();
  const end = new Date(p.end_time).getTime();
  const kind = end <= now ? "past" : start > now ? "future" : "live";
  return { kind, start, end, progress: kind === "live" ? (now - start) / (end - start) : 0 };
}

function statusText(s: Status, now: number, t: (k: string, o: Record<string, unknown>) => string): string {
  const min = (ms: number) => Math.max(1, Math.round(ms / 60_000));
  if (s.kind === "live") return t("liveTV.timeLeftMin", { defaultValue: "Queda {{min}} min", min: min(s.end - now) });
  if (s.kind === "past") return t("liveTV.aired", { defaultValue: "Ya emitido" });
  const m = min(s.start - now);
  return m < 60
    ? t("liveTV.startsInMin", { defaultValue: "Empieza en {{min}} min", min: m })
    : t("liveTV.startsInHours", { defaultValue: "Empieza en {{h}} h", h: Math.round(m / 60) });
}
