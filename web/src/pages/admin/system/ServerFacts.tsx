import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { CheckCircle2, XCircle } from "lucide-react";

import { useSystemStats } from "@/api/hooks";
import { CopyToClipboardButton } from "@/components/common";

// Read-only server facts shown next to the settings they relate to
// (addresses on "Red y acceso", the FFmpeg binary on "Reproducción")
// instead of on the status page, where they used to repeat.

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-0.5 py-2.5 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
      <dt className="shrink-0 text-sm text-text-muted">{label}</dt>
      <dd className="min-w-0 truncate font-mono text-[13px] text-text-secondary sm:text-right">
        {children}
      </dd>
    </div>
  );
}

export function ConnectionFacts() {
  const { t } = useTranslation();
  const { data: stats } = useSystemStats();
  if (!stats) return null;
  return (
    <dl className="divide-y divide-border">
      <Fact label={t("admin.system.bindAddress", { defaultValue: "Escucha en" })}>
        {stats.server.bind_address || "—"}
      </Fact>
      {stats.server.mdns_url && (
        <Fact label={t("admin.system.mdnsURL", { defaultValue: "Red local (mDNS)" })}>
          <span className="inline-flex max-w-full items-center gap-1.5">
            <span className="truncate">{stats.server.mdns_url}</span>
            <CopyToClipboardButton
              value={stats.server.mdns_url}
              label={t("admin.system.copyMdnsURL", { defaultValue: "Copiar URL de la LAN" })}
            />
          </span>
        </Fact>
      )}
    </dl>
  );
}

export function FfmpegFact() {
  const { t } = useTranslation();
  const { data: stats } = useSystemStats();
  if (!stats) return null;
  const ok = stats.ffmpeg.found;
  return (
    <p className="flex min-w-0 items-center gap-2 text-sm text-text-secondary">
      {ok ? (
        <CheckCircle2 className="size-4 shrink-0 text-success" aria-hidden="true" />
      ) : (
        <XCircle className="size-4 shrink-0 text-error" aria-hidden="true" />
      )}
      <span className="shrink-0">FFmpeg</span>
      <span className="min-w-0 truncate font-mono text-[13px] text-text-muted">
        {ok
          ? stats.ffmpeg.path
          : t("admin.system.ffmpegMissing", {
              defaultValue: "no encontrado: no se podrá transcodificar",
            })}
      </span>
    </p>
  );
}
