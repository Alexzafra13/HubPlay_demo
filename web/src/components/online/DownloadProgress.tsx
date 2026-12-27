import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { Check, Clock, RotateCcw, X } from "lucide-react";
import type { AddonDownload } from "@/api/types";
import { useCancelOnlineDownload, useOnlineDownloads, useRetryOnlineDownload } from "@/api/hooks/online";
import { formatBytes } from "@/utils/formatBytes";

const isActive = (s: AddonDownload["status"]) => s === "queued" || s === "downloading" || s === "copying";

// Cuánto falta: "quedan 6 min", "quedan 1 h 20 min".
function eta(secs: number, t: TFunction): string {
  const min = Math.ceil(secs / 60);
  if (min <= 1) return t("online.etaUnderMin");
  if (min < 60) return t("online.etaMin", { min });
  return t("online.etaHours", { h: Math.floor(min / 60), min: min % 60 });
}

// Una descarga como en la lista de la consola: póster, título, episodio o
// año, barra fina y debajo cómo va (velocidad y lo que falta). Terminada,
// lleva a su ficha.
function DownloadRow({
  job,
  onCancel,
  onRetry,
  onOpen,
}: {
  job: AddonDownload;
  onCancel: () => void;
  onRetry: () => void;
  onOpen?: () => void;
}) {
  const { t } = useTranslation();
  const pct = job.bytes_total > 0 ? (job.bytes_done / job.bytes_total) * 100 : 0;
  const active = isActive(job.status);
  const title = job.title || job.name;
  // Bajando: a la izquierda cuánto lleva, a la derecha velocidad y lo que
  // falta (en una sola línea no cabía en el móvil).
  const status = (() => {
    if (job.stalled) return t("online.downloadNoPeers");
    switch (job.status) {
      case "queued":
        return t("online.downloadQueued");
      case "copying":
        return t("online.downloadCopying");
      case "completed":
        return t("online.downloadDone");
      case "failed":
        // Se bajó pero no se pudo pasar a la biblioteca: lo bajado sigue.
        return job.retryable ? t("online.downloadMoveFailed") : t("online.downloadError", { error: job.error ?? "" });
    }
    return t("online.downloadOf", { pct: Math.floor(pct), total: formatBytes(job.bytes_total, "?") });
  })();
  const rate =
    job.status === "downloading" && job.speed && job.speed > 0
      ? [`${formatBytes(job.speed)}/s`, job.bytes_total > job.bytes_done ? eta((job.bytes_total - job.bytes_done) / job.speed, t) : null]
          .filter(Boolean)
          .join(" · ")
      : "";

  const body = (
    <>
      <div className="relative aspect-[2/3] w-11 shrink-0 overflow-hidden rounded-md bg-white/10">
        {job.poster_url ? (
          <img src={job.poster_url} alt="" loading="lazy" className="size-full object-cover" />
        ) : (
          <span className="flex size-full items-center justify-center text-sm font-bold text-white/50">
            {title.charAt(0).toUpperCase()}
          </span>
        )}
        {job.status === "completed" && (
          <span className="absolute inset-0 flex items-center justify-center bg-black/45">
            <Check className="size-5 text-accent" strokeWidth={3} aria-hidden />
          </span>
        )}
      </div>
      <div className="min-w-0 flex-1">
        <p className="truncate text-[15px] font-medium text-white">{title}</p>
        {job.subtitle && <p className="truncate text-xs text-white/55">{job.subtitle}</p>}
        {active && (
          <div className="mt-2 h-1 overflow-hidden rounded-full bg-white/10">
            <div
              className={`h-full rounded-full transition-[width] duration-700 ${job.status === "queued" ? "bg-white/25" : "bg-accent"}`}
              style={{ width: `${job.status === "queued" ? 0 : Math.max(2, pct)}%` }}
            />
          </div>
        )}
        <div
          className={`mt-1.5 flex items-center justify-between gap-3 text-xs ${job.status === "failed" ? "text-red-400" : job.status === "completed" ? "text-accent" : "text-white/60"}`}
        >
          <span className="flex min-w-0 items-center gap-1" title={job.error}>
            {job.status === "queued" && <Clock className="size-3 shrink-0" aria-hidden />}
            <span className="truncate">{status}</span>
          </span>
          {rate && <span className="shrink-0 tabular-nums">{rate}</span>}
        </div>
        {/* En su ficha ya está el botón de descargar. */}
        {job.stalled && job.link && onOpen && (
          <Link to={job.link} onClick={onOpen} className="mt-1 inline-block text-xs font-medium text-accent hover:underline">
            {t("online.downloadPickOther")}
          </Link>
        )}
      </div>
    </>
  );

  return (
    <li className="flex items-center gap-3 rounded-2xl px-2 py-2 transition-colors hover:bg-white/5">
      {job.status === "completed" && job.link ? (
        <Link to={job.link} onClick={onOpen} className="flex min-w-0 flex-1 items-center gap-3">
          {body}
        </Link>
      ) : (
        <div className="flex min-w-0 flex-1 items-center gap-3">{body}</div>
      )}
      {job.status === "failed" && job.retryable && (
        <button
          type="button"
          onClick={onRetry}
          aria-label={t("online.downloadRetry")}
          title={t("online.downloadRetry")}
          className="flex size-9 shrink-0 items-center justify-center rounded-full bg-white/10 text-white transition-colors hover:bg-white/20"
        >
          <RotateCcw className="size-4" aria-hidden />
        </button>
      )}
      <button
        type="button"
        onClick={onCancel}
        aria-label={active ? t("online.downloadCancel") : t("online.downloadDismiss")}
        className="flex size-9 shrink-0 items-center justify-center rounded-full text-white/50 transition-colors hover:bg-white/10 hover:text-white"
      >
        <X className="size-4" aria-hidden />
      </button>
    </li>
  );
}

// Las descargas: las lanzadas desde esta ficha (ids) o todas (la barra de
// arriba). onOpen: al ir a la ficha de una terminada (cierra el panel).
export function DownloadProgress({ ids, onOpen }: { ids?: string[]; onOpen?: () => void }) {
  const { t } = useTranslation();
  const downloads = useOnlineDownloads(ids === undefined || ids.length > 0);
  const cancel = useCancelOnlineDownload();
  const retry = useRetryOnlineDownload();
  const jobs = (downloads.data ?? []).filter((d) => ids === undefined || ids.includes(d.id));
  if (jobs.length === 0) return null;
  // En marcha primero; dentro, como llegaron.
  const sorted = [...jobs].sort((a, b) => Number(isActive(b.status)) - Number(isActive(a.status)));
  return (
    <ul className="-mx-2 flex flex-col gap-0.5" aria-label={t("online.downloadsLabel")}>
      {sorted.map((j) => (
        <DownloadRow
          key={j.id}
          job={j}
          onCancel={() => cancel.mutate(j.id)}
          onRetry={() => retry.mutate(j.id)}
          onOpen={onOpen}
        />
      ))}
    </ul>
  );
}
