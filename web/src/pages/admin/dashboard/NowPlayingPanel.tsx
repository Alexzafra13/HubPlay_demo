import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { useKillAdminStreamSession } from "@/api/hooks";
import type { AdminStreamSession } from "@/api/types";
import { Badge, MutationError } from "@/components/common";
import { GlassPanel } from "@/components/common/GlassPanel";
import { UserAvatar } from "@/components/common/UserAvatar";
import { useWatchTime } from "@/components/admin/dashboard/useWatchTime";
import { thumb } from "@/utils/imageUrl";

const TICKS_PER_MINUTE = 600_000_000;

// "Reproduciendo ahora": una fila por persona y título.
export function NowPlayingPanel({ sessions }: { sessions: AdminStreamSession[] }) {
  const kill = useKillAdminStreamSession();
  return (
    <div className="flex flex-col gap-2">
      <MutationError of={[kill]} />
      <GlassPanel className="px-5">
        <ul className="divide-y divide-white/10">
          {sessions.map((s) => (
            <SessionRow
              key={`${s.session_id ?? s.kind}:${s.user_id}:${s.item_id}`}
              session={s}
              onKill={(sessionID) => kill.mutate({ sessionID })}
              killing={kill.isPending && kill.variables.sessionID === s.session_id}
            />
          ))}
        </ul>
      </GlassPanel>
    </div>
  );
}

function SessionRow({
  session: s,
  onKill,
  killing,
}: {
  session: AdminStreamSession;
  onKill: (sessionID: string) => void;
  killing: boolean;
}) {
  const { t } = useTranslation();
  const watchTime = useWatchTime();
  const poster = thumb(s.poster_url, 80);
  const live = s.kind === "channel";
  const title = s.item_title || s.item_id;
  const subtitle = live
    ? t("admin.nowPlaying.liveTV")
    : [s.item_subtitle, s.kind === "peer" && t("admin.nowPlaying.fromPeer")].filter(Boolean).join(" · ");
  const sessionID = s.session_id;
  const { position_ticks: position = 0, duration_ticks: duration = 0 } = s;
  const known = position > 0 && duration > 0;
  const minutes = (ticks: number) => watchTime(Math.floor(ticks / TICKS_PER_MINUTE));

  return (
    <li className="flex items-center gap-4 py-4">
      <span className="grid h-[4.5rem] w-12 shrink-0 place-items-center overflow-hidden rounded-md bg-white/12">
        {poster && (
          <img src={poster} alt="" className={live ? "w-full object-contain p-1" : "size-full object-cover"} />
        )}
      </span>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        <div className="min-w-0">
          {s.kind === "item" ? (
            <Link
              to={`/items/${s.item_id}`}
              className="block truncate text-sm font-medium text-text-primary transition-colors hover:text-accent"
            >
              {title}
            </Link>
          ) : (
            <span className="block truncate text-sm font-medium text-text-primary">{title}</span>
          )}
          {subtitle && <span className="block truncate text-xs text-text-muted">{subtitle}</span>}
        </div>
        {known && <ProgressLine ratio={position / duration} />}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5 text-xs text-text-secondary">
          <Viewer session={s} />
          <MethodBadge session={s} />
          {known && (
            <span className="tabular-nums text-text-muted sm:ml-auto">
              {t("admin.nowPlaying.position", { position: minutes(position), total: minutes(duration) })}
            </span>
          )}
        </div>
      </div>
      {sessionID && (
        <button
          type="button"
          onClick={() => onKill(sessionID)}
          disabled={killing}
          aria-label={t("admin.nowPlaying.stopTitle", { title })}
          className="shrink-0 self-start rounded-md bg-error/10 px-3 py-1.5 text-xs font-medium text-error hover:bg-error/20 disabled:opacity-60 sm:self-center"
        >
          {killing ? t("admin.nowPlaying.stopping") : t("admin.nowPlaying.stop")}
        </button>
      )}
    </li>
  );
}

function ProgressLine({ ratio }: { ratio: number }) {
  return (
    <span aria-hidden="true" className="h-1 overflow-hidden rounded-full bg-white/12">
      <span className="block h-full rounded-full bg-accent" style={{ width: `${Math.min(1, ratio) * 100}%` }} />
    </span>
  );
}

function Viewer({ session: s }: { session: AdminStreamSession }) {
  const { t } = useTranslation();
  // Lo que pide un servidor amigo llega como "peer:<id>".
  if (s.user_id.startsWith("peer:")) return <span>{t("admin.nowPlaying.peerViewer")}</span>;
  if (!s.username) return <span className="truncate">{s.user_id}</span>;
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <UserAvatar
        user={{
          username: s.username,
          display_name: s.display_name ?? "",
          avatar_color: s.avatar_color,
          avatar_image_url: s.avatar_image_url,
        }}
        size="xs"
      />
      <span className="truncate">{s.display_name || s.username}</span>
    </span>
  );
}

// Solo destaca lo que hace trabajar al servidor.
function MethodBadge({ session: { method, profile } }: { session: AdminStreamSession }) {
  const { t } = useTranslation();
  switch (method) {
    case "Transcode":
      return (
        <Badge variant="warning">
          {[t("admin.nowPlaying.transcode"), profile].filter(Boolean).join(" · ")}
        </Badge>
      );
    case "DirectStream":
      return <Badge className="bg-white/10">{t("admin.nowPlaying.remux")}</Badge>;
    case "DirectPlay":
      return <Badge className="bg-white/10">{t("admin.nowPlaying.original")}</Badge>;
    default:
      return null;
  }
}
