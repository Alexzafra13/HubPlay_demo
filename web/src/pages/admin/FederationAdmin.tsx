import { useTranslation } from "react-i18next";
import { usePairingRequests, usePeers, useServerIdentity } from "@/api/hooks/federation";
import { Spinner } from "@/components/common";
import { IdentityCard } from "./federation/IdentityCard";
import { InviteFriendCard } from "./federation/InviteFriendCard";
import { JoinWithLinkCard } from "./federation/JoinWithLinkCard";
import { PeersTable } from "./federation/PeersTable";
import { PendingRequestsSection } from "./federation/PendingRequestsSection";
import { ErrorBanner } from "./federation/_shared";
import { AdminPageHeader } from "./AdminPageHeader";

// Servidores amigos — one way to connect, built for people who don't
// know what a fingerprint is:
//
//   1. "Invitar a un amigo" makes a single link (+ QR) to send by chat.
//   2. The friend pastes it in "Tengo una invitación"; their server
//      verifies our key automatically and asks "¿Conectar con …?".
//   3. Both appear in "Tus servidores amigos".
//
// The fingerprint / words used to be the human-run security step;
// they now live under "Tu servidor" for whoever wants to check them,
// because the link check does the same job every time.
export default function FederationAdmin() {
  const { t } = useTranslation();
  const identity = useServerIdentity();
  const peers = usePeers();
  const peerCount = peers.data?.length ?? 0;
  const pairing = usePairingRequests();
  const hasPending = (pairing.data ?? []).some((r) => r.status === "pending");

  return (
    <div className="flex flex-col gap-8">
      <AdminPageHeader section="servers" flush />

      <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
        <InviteFriendCard />
        <JoinWithLinkCard />
      </div>

      {/* Requests sent with the older "request by address" flow (or by
          peers on older versions): only when there is one to answer. */}
      {hasPending && (
        <section className="min-w-0">
          <SectionHeading>
            {t("admin.federation.pending.heading", {
              defaultValue: "Peticiones pendientes",
            })}
          </SectionHeading>
          <PendingRequestsSection />
        </section>
      )}

      <section className="min-w-0">
        <div className="mb-3 flex items-baseline justify-between gap-3">
          <SectionHeading className="mb-0">
            {t("admin.federation.peers.headingFriends", {
              defaultValue: "Tus servidores amigos",
            })}
          </SectionHeading>
          {peerCount > 0 && (
            <span className="text-sm text-text-muted tabular-nums">
              {peerCount === 1
                ? t("admin.federation.peers.count.one", { defaultValue: "1 servidor" })
                : t("admin.federation.peers.count.other", {
                    defaultValue: "{{count}} servidores",
                    count: peerCount,
                  })}
            </span>
          )}
        </div>
        {peers.isLoading ? (
          <Spinner />
        ) : peers.error ? (
          <ErrorBanner message={String(peers.error)} />
        ) : (
          <PeersTable peers={peers.data ?? []} />
        )}
      </section>

      <section className="min-w-0">
        <SectionHeading>
          {t("admin.federation.identity.headingYours", {
            defaultValue: "Tu servidor",
          })}
        </SectionHeading>
        <p className="-mt-1 mb-3 text-sm text-text-muted">
          {t("admin.federation.identity.hintYours", {
            defaultValue:
              "Así te ven tus amigos. Pon un nombre que reconozcan, como «Casa de Ana».",
          })}
        </p>
        {identity.isLoading ? (
          <Spinner />
        ) : identity.error ? (
          <ErrorBanner message={String(identity.error)} />
        ) : identity.data ? (
          <div className="max-w-2xl">
            <IdentityCard info={identity.data} />
          </div>
        ) : null}
      </section>
    </div>
  );
}

function SectionHeading({
  children,
  className = "mb-3",
}: {
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <h2 className={`text-base font-semibold text-text-primary ${className}`}>{children}</h2>
  );
}
