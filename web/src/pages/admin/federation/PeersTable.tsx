import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
  ChevronDown,
  ChevronRight,
  Globe,
  ShieldOff,
} from "lucide-react";
import { useRefreshPeer, useRevokePeer } from "@/api/hooks/federation";
import { KebabMenu, MutationError, UserAvatar } from "@/components/common";
import type { FederationPeer } from "@/api/types";
import { relativeTime } from "@/utils/relativeTime";
import { ErrorBanner } from "./_shared";
import { SharesPanel } from "./SharesPanel";

// PeersTable lists every paired (and revoked) peer with status,
// fingerprint, base URL, and per-peer actions: expand to manage
// shares, or revoke.

export function PeersTable({ peers }: { peers: FederationPeer[] }) {
  const { t, i18n } = useTranslation();
  const revoke = useRevokePeer();
  const refresh = useRefreshPeer();
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [refreshingId, setRefreshingId] = useState<string | null>(null);

  if (peers.length === 0) {
    return <EmptyPeers />;
  }

  const handleRevoke = (peer: FederationPeer) => {
    if (
      !window.confirm(
        t("admin.federation.peers.revokeConfirm", { name: peer.name }),
      )
    ) {
      return;
    }
    revoke.mutate(peer.id);
  };

  const handleRefresh = (peer: FederationPeer) => {
    setRefreshingId(peer.id);
    refresh.mutate(peer.id, {
      onSettled: () => setRefreshingId(null),
    });
  };

  const toggle = (peerId: string) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(peerId)) {
        next.delete(peerId);
      } else {
        next.add(peerId);
      }
      return next;
    });
  };

  return (
    <div className="flex flex-col gap-2">
      {refresh.error && (
        <ErrorBanner
          message={t("admin.federation.peers.refreshFailed", {
            defaultValue:
              "No se pudo refrescar el branding del peer. Comprueba que esté online y vuelve a intentarlo.",
          })}
        />
      )}
      <MutationError of={[revoke]} />
      {/* No overflow clipping: each row's "⋯" menu drops below it. */}
      <div className="rounded-lg border border-border">
        <ul className="divide-y divide-border">
        {peers.map((peer) => {
          const isPaired = peer.status === "paired";
          const isExpanded = expanded.has(peer.id);
          const lastSeen = peerLastSeen(peer, i18n.language);
          const isRefreshing = refreshingId === peer.id;

          return (
              <li key={peer.id} className="bg-bg-card transition-colors first:rounded-t-lg last:rounded-b-lg hover:bg-bg-elevated">
                <div className="flex items-center gap-3 px-3 py-3 sm:px-4">
                  {/* Expand chevron — only on paired peers, since
                      that's the only state with shares to manage. */}
                  <button
                    type="button"
                    onClick={() => isPaired && toggle(peer.id)}
                    disabled={!isPaired}
                    aria-expanded={isExpanded}
                    aria-label={
                      isExpanded
                        ? t("admin.federation.peers.collapseShares")
                        : t("admin.federation.peers.manageShares")
                    }
                    className="inline-flex size-6 flex-none items-center justify-center rounded text-text-muted hover:bg-bg-base hover:text-text-primary disabled:cursor-default disabled:opacity-30 disabled:hover:bg-transparent transition-colors"
                  >
                    {isExpanded ? (
                      <ChevronDown className="size-4" />
                    ) : (
                      <ChevronRight className="size-4" />
                    )}
                  </button>

                  {/* Avatar del remoto: si el peer subió foto la
                      pintamos directa; si solo tiene color hex,
                      iniciales sobre ese color; si nada, UserAvatar
                      cae a la paleta determinista derivada del
                      server_uuid + iniciales del nombre — mismo
                      patrón que para usuarios. */}
                  <UserAvatar
                    user={{
                      username: peer.server_uuid || peer.name,
                      display_name: peer.name,
                      avatar_color: peer.avatar_color,
                      avatar_image_url: peer.avatar_image_url ?? null,
                    }}
                    size="md"
                  />

                  {/* Name + URL stack. Name is the primary read
                      target; URL is metadata, smaller and muted. */}
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <p className="truncate font-medium text-text-primary">
                        {peer.name}
                      </p>
                      <StatusDot status={peer.status} lastSeen={lastSeen} />
                    </div>
                    <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-muted">
                      <span className="inline-flex items-center gap-1">
                        <Globe className="size-3" />
                        <span className="truncate">{peer.base_url}</span>
                      </span>
                      {lastSeen && (
                        <span className="inline-flex items-center gap-1 before:content-['·'] before:opacity-50">
                          <span className="ml-1">{lastSeen.label}</span>
                        </span>
                      )}
                    </div>
                  </div>

                  {/* One "⋯" like every other admin row; "Desconectar" is
                      destructive, so it lives in the menu, not as a red
                      button competing with the friend's name. */}
                  {peer.status !== "revoked" && (
                    <KebabMenu
                      ariaLabel={t("admin.federation.peers.actionsFor", {
                        defaultValue: "Acciones para {{name}}",
                        name: peer.name,
                      })}
                      items={[
                        {
                          label: isExpanded
                            ? t("admin.federation.peers.collapseShares")
                            : t("admin.federation.peers.whatYouShare", {
                                defaultValue: "Qué compartes",
                              }),
                          onClick: () => toggle(peer.id),
                          hidden: !isPaired,
                        },
                        {
                          label: t("admin.federation.peers.refreshBranding", {
                            defaultValue: "Actualizar nombre y foto",
                          }),
                          onClick: () => handleRefresh(peer),
                          disabled: isRefreshing,
                          hidden: !isPaired,
                        },
                        {
                          label: t("admin.federation.peers.revoke"),
                          onClick: () => handleRevoke(peer),
                          disabled: revoke.isPending,
                          danger: true,
                        },
                      ]}
                    />
                  )}
                </div>
                {isPaired && isExpanded && (
                  <div className="border-t border-border bg-bg-base p-4">
                    <SharesPanel peer={peer} />
                  </div>
                )}
              </li>
          );
        })}
        </ul>
      </div>
    </div>
  );
}

// EmptyPeers — friendly empty state. The original was a one-line
// muted paragraph that read like an error; this one explains the
// happy path and points the admin at the right CTA above.
function EmptyPeers() {
  const { t } = useTranslation();
  return (
    <p className="rounded-(--radius-md) border border-dashed border-border px-4 py-5 text-sm text-text-muted">
      {t("admin.federation.peers.emptyShort", {
        defaultValue:
          "Aún no tienes servidores amigos. Crea una invitación o pega la que te hayan enviado.",
      })}
    </p>
  );
}

// StatusDot — combines pairing status with last-seen heartbeat into
// a single severity dot + short label. We don't have a real "online
// now" probe so we infer: paired + last_seen within 5 min + status
// 200 → online; paired but stale → drowsy; revoked → off; pending →
// neutral. Trade-off between accuracy and admin clarity.
function StatusDot({
  status,
  lastSeen,
}: {
  status: FederationPeer["status"];
  lastSeen: ReturnType<typeof peerLastSeen>;
}) {
  const { t } = useTranslation();
  if (status === "revoked") {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-error/10 px-2 py-0.5 text-[10px] font-medium text-error">
        <ShieldOff className="size-3" />
        {t("admin.federation.peers.status.revoked")}
      </span>
    );
  }
  if (status === "pending") {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full bg-warning/10 px-2 py-0.5 text-[10px] font-medium text-warning">
        <span className="size-1.5 rounded-full bg-warning" />
        {t("admin.federation.peers.status.pending")}
      </span>
    );
  }
  // Paired. Layer "online vs last seen" on top.
  const online = lastSeen?.online ?? false;
  return (
    <span
      className={[
        "inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[10px] font-medium",
        online
          ? "bg-success/10 text-success"
          : "bg-bg-base text-text-secondary border border-border-subtle",
      ].join(" ")}
    >
      <span
        className={[
          "size-1.5 rounded-full",
          online ? "bg-success" : "bg-text-muted",
        ].join(" ")}
      />
      {online
        ? t("admin.federation.peers.status.online", {
            defaultValue: "Online",
          })
        : t("admin.federation.peers.status.paired")}
    </span>
  );
}

// peerLastSeen — derives a short relative-time label and an "online"
// flag from last_seen_at + last_seen_status_code. Online means we
// pinged the peer within the last 5 minutes and got a 2xx. Anything
// older or non-200 falls back to a relative timestamp.
function peerLastSeen(peer: FederationPeer, locale: string): {
  label: string;
  online: boolean;
} | null {
  if (!peer.last_seen_at) return null;
  const ts = new Date(peer.last_seen_at).getTime();
  if (Number.isNaN(ts)) return null;
  const ageMs = Date.now() - ts;
  const ageMin = Math.floor(ageMs / 60_000);
  const ok =
    peer.last_seen_status_code !== undefined &&
    peer.last_seen_status_code >= 200 &&
    peer.last_seen_status_code < 300;
  const online = ok && ageMin < 5;

  return { label: relativeTime(peer.last_seen_at, locale), online };
}
