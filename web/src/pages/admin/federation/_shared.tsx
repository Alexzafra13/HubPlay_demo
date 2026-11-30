// Small primitives shared across the federation-admin sub-pages.
// Lifted out of the original 684-LOC `FederationAdmin.tsx` so each
// section file (IdentityCard / InviteSection / AcceptSection /
// PeersTable) imports the same pieces instead of redefining them.

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/common/Button";

export function Label({ children }: { children: React.ReactNode }) {
  return <p className="text-xs uppercase tracking-wide text-text-muted">{children}</p>;
}

export function CopyButton({ text }: { text: string }) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);

  const copyToClipboard = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      // Some browsers gate clipboard on insecure context (HTTP). Fall
      // back to a no-op — the user can still read the field manually.
    }
  };

  return (
    <Button variant="secondary" size="sm" onClick={copyToClipboard}>
      {copied ? t("admin.federation.copied") : t("admin.federation.copy")}
    </Button>
  );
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
