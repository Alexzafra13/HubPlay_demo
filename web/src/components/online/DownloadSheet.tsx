import { useTranslation } from "react-i18next";
import { Download } from "lucide-react";
import type { StreamCandidate } from "@/api/types";
import { useOnlineStreams, useStartOnlineDownload } from "@/api/hooks/online";
import { ApiError } from "@/api/types";
import { Sheet } from "@/components/common";
import { languageLabel } from "@/components/player/audioTracks";
import { formatBytes } from "@/utils/formatBytes";
import { sortByLanguage, useAudioLang } from "./audioLang";

// Elegir de qué fuente descargar a la biblioteca: peso, pares e idioma de
// cada una. Todas, también las de otros idiomas (se ve cuál es cuál). Por
// ahora solo torrents: los enlaces (debrid) salen sin botón.
export function DownloadSheet({
  type,
  id,
  label,
  open,
  onClose,
  onStarted,
}: {
  type: string;
  /** Película o episodio ("tt1:1:2"). */
  id: string;
  label: string;
  open: boolean;
  onClose: () => void;
  onStarted: (jobId: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const locale: "es" | "en" = i18n.language?.startsWith("en") ? "en" : "es";
  const lang = useAudioLang();
  const streams = useOnlineStreams(type, id, open, true);
  const start = useStartOnlineDownload();
  // Las del idioma de la app primero; entre ellas, las que más gente comparte.
  const sorted = sortByLanguage(
    [...(streams.data?.candidates ?? [])].sort((a, b) => (b.seeders ?? 0) - (a.seeders ?? 0)),
    lang,
  );

  const pick = (c: StreamCandidate) =>
    start.mutate({ type, id, key: c.key }, { onSuccess: (job) => (onStarted(job.id), onClose()) });

  return (
    <Sheet isOpen={open} onClose={onClose} title={t("online.downloadTitle")} description={label} size="lg">
      {streams.isLoading && <p className="py-6 text-center text-sm text-text-muted">{t("online.searching")}</p>}
      {streams.data && sorted.length === 0 && (
        <p className="py-6 text-center text-sm text-text-muted">{t("online.noSources")}</p>
      )}
      {start.error && (
        <p className="mb-3 text-sm text-red-400" role="alert">
          {start.error instanceof ApiError ? start.error.message : t("online.downloadFailed")}
        </p>
      )}
      <ul className="flex flex-col gap-1">
        {sorted.map((c) => (
          <li key={c.key} className="flex items-center gap-3 rounded-(--radius-md) px-2 py-2 hover:bg-white/5">
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm text-text-primary" title={c.label}>
                {c.label}
              </p>
              <p className="text-xs text-text-muted">
                {[
                  c.size ? formatBytes(c.size) : null,
                  c.seeders ? t("online.seeders", { count: c.seeders }) : null,
                  c.langs?.length ? c.langs.map((l) => languageLabel(l, locale)).join(" / ") : null,
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
            </div>
            {c.torrent ? (
              <button
                type="button"
                disabled={start.isPending}
                onClick={() => pick(c)}
                aria-label={t("online.downloadThis")}
                className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-full bg-white px-3 text-xs font-semibold text-black hover:bg-white/85 disabled:opacity-50"
              >
                <Download className="size-3.5" aria-hidden />
                {t("online.download")}
              </button>
            ) : (
              <span className="shrink-0 text-xs text-text-muted">{t("online.downloadOnlyTorrents")}</span>
            )}
          </li>
        ))}
      </ul>
      {(streams.data?.dropped.no_disk ?? 0) > 0 && (
        <p className="mt-3 text-xs text-amber-300">{t("online.hiddenNoDisk", { count: streams.data?.dropped.no_disk })}</p>
      )}
      <p className="mt-4 text-xs text-text-muted">{t("online.downloadNote")}</p>
    </Sheet>
  );
}
