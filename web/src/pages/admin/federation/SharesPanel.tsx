import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useCreatePeerShare, useDeletePeerShare, usePeerShares } from "@/api/hooks/federation";
import { useAllLibraries } from "@/api/hooks/media";
import type { FederationLibraryShare, FederationPeer, Library } from "@/api/types";
import { MutationError, Spinner } from "@/components/common";
import { GlassCheckbox } from "@/components/common/GlassToggle";
import { ErrorBanner } from "./_shared";

const SCOPES = [
  { scope: "can_play", col: "play" },
  { scope: "can_download", col: "download" },
  { scope: "can_livetv", col: "livetv" },
] as const;

type Scope = (typeof SCOPES)[number]["scope"];

// SharesPanel — per-peer expansion that lists every local library
// with toggles for "shared" + scope (play / download / livetv).
// browse defaults to true when shared. Auto-saves on each change
// (idempotent UPSERT on the backend).
export function SharesPanel({ peer }: { peer: FederationPeer }) {
  const { t } = useTranslation();
  const libraries = useAllLibraries();
  const shares = usePeerShares(peer.id, true);
  const create = useCreatePeerShare(peer.id);
  const remove = useDeletePeerShare(peer.id);

  const sharesByLibrary = useMemo(() => {
    const m = new Map<string, FederationLibraryShare>();
    for (const s of shares.data ?? []) {
      m.set(s.library_id, s);
    }
    return m;
  }, [shares.data]);

  if (libraries.isLoading || shares.isLoading) {
    return <Spinner />;
  }
  if (libraries.error) {
    return <ErrorBanner message={libraries.error.message} />;
  }
  if (shares.error) {
    return <ErrorBanner message={shares.error.message} />;
  }

  const handleShareToggle = (lib: Library) => {
    const existing = sharesByLibrary.get(lib.id);
    if (existing) {
      remove.mutate(existing.id);
    } else {
      create.mutate({
        libraryID: lib.id,
        canBrowse: true,
        canPlay: true,
        canDownload: false,
        canLiveTV: false,
      });
    }
  };

  const handleScopeToggle = (
    share: FederationLibraryShare,
    scope: Scope,
  ) => {
    create.mutate({
      libraryID: share.library_id,
      canBrowse: share.can_browse,
      canPlay: scope === "can_play" ? !share.can_play : share.can_play,
      canDownload:
        scope === "can_download" ? !share.can_download : share.can_download,
      canLiveTV: scope === "can_livetv" ? !share.can_livetv : share.can_livetv,
    });
  };

  const libs = libraries.data ?? [];
  if (libs.length === 0) {
    return (
      <p className="text-sm text-text-muted">
        {t("admin.federation.shares.noLibraries")}
      </p>
    );
  }

  return (
    <div className="flex flex-col gap-3">
      <div>
        <h4 className="text-sm font-semibold text-text-primary">
          {t("admin.federation.shares.heading", { name: peer.name })}
        </h4>
        <p className="mt-1 text-xs text-text-muted">
          {t("admin.federation.shares.hint")}
        </p>
      </div>
      <div className="overflow-x-auto rounded-md border border-border bg-bg-elevated">
        <table className="w-full text-sm">
          <thead>
            <tr className="border-b border-border text-left text-xs text-text-muted">
              <th className="px-3 py-2 font-semibold">
                {t("admin.federation.shares.col.library")}
              </th>
              <th className="px-3 py-2 font-semibold">
                {t("admin.federation.shares.col.shared")}
              </th>
              {SCOPES.map(({ scope, col }) => (
                <th key={scope} className="px-3 py-2 font-semibold">
                  {t(`admin.federation.shares.col.${col}`)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {libs.map((lib) => {
              const share = sharesByLibrary.get(lib.id);
              return (
                <tr key={lib.id} className="border-t border-border">
                  <td className="px-3 py-2">
                    <div className="font-medium text-text-primary">{lib.name}</div>
                    <div className="text-xs text-text-muted">{lib.content_type}</div>
                  </td>
                  <td className="px-3 py-2">
                    <GlassCheckbox
                      checked={!!share}
                      onChange={() => handleShareToggle(lib)}
                      disabled={create.isPending || remove.isPending}
                      aria-label={`${lib.name} — ${t("admin.federation.shares.col.shared")}`}
                    />
                  </td>
                  {SCOPES.map(({ scope, col }) => (
                    <td key={scope} className="px-3 py-2">
                      <GlassCheckbox
                        checked={share?.[scope] ?? false}
                        onChange={() => share && handleScopeToggle(share, scope)}
                        disabled={!share || create.isPending}
                        aria-label={`${lib.name} — ${t(`admin.federation.shares.col.${col}`)}`}
                      />
                    </td>
                  ))}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <MutationError of={[create, remove]} />
    </div>
  );
}
