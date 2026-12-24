// LiveNowRail — «En directo ahora»: canales con lo que emiten en este momento.
// Primero los favoritos y los que más ve cada uno (lo ordena el servidor).

import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { useHomeLiveNow } from "@/api/hooks";
import { useNowTick } from "@/hooks/useNowTick";
import type { HomeLiveNowChannel } from "@/api/types";
import { Skeleton } from "@/components/common";
import { ChannelTile } from "./ChannelTile";
import { HomeRail } from "./HomeRail";
import { WIDE_ITEM } from "./railSizes";

export function LiveNowRail() {
  const { t } = useTranslation();
  const { data, isLoading, isError } = useHomeLiveNow();

  if (isError) return null;

  if (isLoading) {
    return (
      <HomeRail title={t("home.liveNow", { defaultValue: "En directo ahora" })}>
        {Array.from({ length: 5 }, (_, i) => (
          <div key={`live-skeleton-${i}`} className={WIDE_ITEM}>
            <Skeleton variant="rectangular" className="aspect-video w-full rounded-md" />
            <Skeleton variant="text" width="70%" className="mt-2" />
          </div>
        ))}
      </HomeRail>
    );
  }

  const channels = data ?? [];
  if (channels.length === 0) return null;

  return (
    <HomeRail
      title={t("home.liveNow", { defaultValue: "En directo ahora" })}
      linkTo="/live-tv"
    >
      {channels.map((ch) => (
        <LiveNowCard key={ch.channel_id} channel={ch} />
      ))}
    </HomeRail>
  );
}

interface LiveNowCardProps {
  channel: HomeLiveNowChannel;
}

function LiveNowCard({ channel }: LiveNowCardProps) {
  const { t } = useTranslation();
  // 30 s tick is enough granularity for "Queda 42min" — paying for a
  // per-second re-render across N rail cards isn't worth the polish.
  const now = useNowTick();
  // Link to the Live TV surface with the channel pre-selected.
  // LiveTV.tsx accepts ?channel=<id> and focuses that channel on mount.
  const href = `/live-tv?channel=${encodeURIComponent(channel.channel_id)}`;

  const epg = computeEpgState(channel, now);

  return (
    <Link
      to={href}
      className={`group flex flex-col gap-2 ${WIDE_ITEM}`}
    >
      <ChannelTile
        name={channel.channel_name}
        logoUrl={channel.channel_logo}
        color={channel.logo_bg}
        programImage={channel.program_icon}
        progress={epg?.progress}
      />
      <div className="flex flex-col gap-0.5 px-0.5">
        <p className="truncate text-sm font-medium text-text-primary transition-colors group-hover:text-white">
          {channel.program_title ?? channel.channel_name}
        </p>
        {channel.program_title && (
          <p className="flex min-w-0 text-xs text-text-muted">
            <span className="truncate">{channel.channel_name}</span>
            {epg && <span className="shrink-0 whitespace-pre"> · {formatRemaining(epg.remainingMs, t)}</span>}
          </p>
        )}
      </div>
    </Link>
  );
}

interface EpgState {
  progress: number;
  remainingMs: number;
}

// computeEpgState collapses program_start/program_end + the current
// epoch ms into the two values the card needs. Returns null when:
//   - either timestamp is missing (channel has no EPG join, or the
//     program straddled an EPG-prune window);
//   - the dates fail to parse;
//   - the program window is degenerate (end <= start) or already in
//     the past.
// Returning null lets the card silently fall back to the no-EPG
// layout instead of showing a 0%/100% bar that lies about state.
function computeEpgState(channel: HomeLiveNowChannel, now: number): EpgState | null {
  if (!channel.program_start || !channel.program_end) return null;
  const start = Date.parse(channel.program_start);
  const end = Date.parse(channel.program_end);
  if (Number.isNaN(start) || Number.isNaN(end)) return null;
  const duration = end - start;
  if (duration <= 0) return null;
  const remainingMs = end - now;
  if (remainingMs <= 0) return null;
  const elapsed = now - start;
  const progress = Math.min(100, Math.max(0, (elapsed / duration) * 100));
  return { progress, remainingMs };
}

// formatRemaining picks the granularity the user actually cares
// about: seconds when the program is about to end, plain minutes
// for the common case, hours+minutes when there's more than an
// hour left. Mirrors Plex's "1h 12min left" / "Queda 8min" format.
function formatRemaining(remainingMs: number, t: TFunction): string {
  const totalSeconds = Math.max(0, Math.round(remainingMs / 1000));
  if (totalSeconds < 60) {
    return t("home.remainingSeconds", {
      seconds: totalSeconds,
      defaultValue: `Queda ${totalSeconds}s`,
    });
  }
  const totalMinutes = Math.floor(totalSeconds / 60);
  if (totalMinutes < 60) {
    return t("home.remainingMinutes", {
      minutes: totalMinutes,
      defaultValue: `Queda ${totalMinutes}min`,
    });
  }
  const hours = Math.floor(totalMinutes / 60);
  const minutes = totalMinutes % 60;
  return t("home.remainingHours", {
    hours,
    minutes,
    defaultValue: `Queda ${hours}h ${minutes}min`,
  });
}
