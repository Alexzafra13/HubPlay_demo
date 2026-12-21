import { useTranslation } from "react-i18next";
import { X } from "lucide-react";
import { useCancelOnlineDownload, useOnlineDownloads } from "@/api/hooks/online";
import { ProgressBar } from "@/components/common";
import { formatBytes } from "@/utils/formatBytes";

// Cómo van las descargas que se lanzaron desde esta ficha.
export function DownloadProgress({ ids }: { ids: string[] }) {
  const { t } = useTranslation();
  const downloads = useOnlineDownloads(ids.length > 0);
  const cancel = useCancelOnlineDownload();
  const jobs = (downloads.data ?? []).filter((d) => ids.includes(d.id));
  if (jobs.length === 0) return null;
  return (
    <ul className="flex flex-col gap-3" aria-label={t("online.downloadsLabel")}>
      {jobs.map((j) => {
        const pct = j.bytes_total > 0 ? (j.bytes_done / j.bytes_total) * 100 : 0;
        const active = j.status === "queued" || j.status === "downloading";
        return (
          <li key={j.id} className="flex items-center gap-3">
            <div className="min-w-0 flex-1">
              <div className="flex items-baseline justify-between gap-3 text-sm">
                <span className="truncate text-text-primary">{j.name}</span>
                <span className="shrink-0 text-xs text-text-muted">
                  {j.status === "failed"
                    ? t("online.downloadError", { error: j.error ?? "" })
                    : j.status === "completed"
                      ? t("online.downloadDone")
                      : j.status === "copying"
                        ? t("online.downloadCopying")
                        : j.status === "queued"
                          ? t("online.downloadQueued")
                          : `${Math.floor(pct)} % · ${formatBytes(j.bytes_done)} / ${formatBytes(j.bytes_total, "?")}`}
                </span>
              </div>
              {j.status !== "failed" && j.status !== "completed" && <ProgressBar value={pct} size="sm" className="mt-1.5" />}
            </div>
            {active && (
              <button
                type="button"
                onClick={() => cancel.mutate(j.id)}
                aria-label={t("online.downloadCancel")}
                className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-muted hover:bg-white/10 hover:text-text-primary"
              >
                <X className="size-4" aria-hidden />
              </button>
            )}
          </li>
        );
      })}
    </ul>
  );
}
