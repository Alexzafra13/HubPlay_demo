// Small primitives shared across the federation-admin sub-pages.
// Lifted out of the original 684-LOC `FederationAdmin.tsx` so each
// section file (IdentityCard / InviteSection / AcceptSection /
// PeersTable) imports the same pieces instead of redefining them.


export function Label({ children }: { children: React.ReactNode }) {
  return <p className="text-xs uppercase tracking-wide text-text-muted">{children}</p>;
}

export function ErrorBanner({
  message,
  className = "",
}: {
  message: string;
  className?: string;
}) {
  return (
    <p className={`rounded border border-danger/40 bg-danger/5 p-3 text-sm text-danger ${className}`}>
      {message}
    </p>
  );
}
