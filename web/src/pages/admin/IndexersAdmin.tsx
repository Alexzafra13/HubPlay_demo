import { useTranslation } from "react-i18next";
import { ExternalLink } from "lucide-react";
import { IndexersPanel } from "@/components/admin/IndexersPanel";
import { DownloadsPanel } from "@/components/admin/DownloadsPanel";
import { AdminPageHeader } from "./AdminPageHeader";

// IndexersAdmin — centralized admin home for the torrent/source stack:
// manage Torznab/Prowlarr indexers, plus quick links to the bundled
// Prowlarr and FlareSolverr UIs (served under /prowlarr on the same
// domain when using the bundled reverse-proxy setup).
export default function IndexersAdmin() {
  const { t } = useTranslation();

  // Same-origin path-based links (work local + remote via the proxy).
  const origin = typeof window !== "undefined" ? window.location.origin : "";

  return (
    <div className="flex flex-col gap-6">
      <AdminPageHeader
        section="indexers"
        flush
        actions={
          <a
            href={`${origin}/prowlarr/`}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1.5 rounded-[--radius-sm] border border-border bg-bg-card px-3 py-1.5 text-sm text-text-secondary transition-colors hover:border-border-strong hover:text-text-primary"
          >
            <ExternalLink className="size-4" />
            {t("indexersAdmin.openProwlarr", { defaultValue: "Abrir Prowlarr" })}
          </a>
        }
      />
      <p className="-mt-2 text-sm text-text-muted">
        {t("indexersAdmin.prowlarrHint", {
          defaultValue:
            "En Prowlarr añades/activas los trackers. Para los protegidos por Cloudflare, usa el proxy FlareSolverr.",
        })}
      </p>

      <DownloadsPanel />
      <IndexersPanel />
    </div>
  );
}
