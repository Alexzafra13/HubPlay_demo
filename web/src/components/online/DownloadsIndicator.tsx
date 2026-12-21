import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { AnimatePresence, m } from "framer-motion";
import { Check, Download } from "lucide-react";
import { useOnlineDownloads } from "@/api/hooks/online";
import { HubGlass } from "@/components/liquid-glass/HubGlass";
import { DownloadProgress } from "./DownloadProgress";
import { BottomSheet } from "@/components/player/BottomSheet";
import { useIsMobile } from "@/hooks/useIsMobile";

const isActive = (s: string) => s === "queued" || s === "downloading" || s === "copying";

// Las descargas a la biblioteca, siempre a mano mientras se navega (como la
// consola cuando baja un juego): un anillo con el progreso en la barra de
// arriba y, al pulsarlo, la lista. Solo admin; sin descargas no se ve.
export function DownloadsIndicator() {
  const { t } = useTranslation();
  const { data } = useOnlineDownloads(true);
  const [open, setOpen] = useState(false);
  const isMobile = useIsMobile();
  const ref = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!open || isMobile) return;
    const outside = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("mousedown", outside);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", outside);
      document.removeEventListener("keydown", esc);
    };
  }, [open, isMobile]);

  const jobs = data ?? [];
  if (jobs.length === 0) return null;
  const active = jobs.filter((j) => isActive(j.status));
  const total = active.reduce((n, j) => n + j.bytes_total, 0);
  const done = active.reduce((n, j) => n + j.bytes_done, 0);
  const pct = total > 0 ? done / total : 0;
  const finished = jobs.length - active.length;
  const summary = [
    active.length > 0 ? t("online.downloadsRunning", { count: active.length }) : null,
    finished > 0 ? t("online.downloadsFinished", { count: finished }) : null,
  ]
    .filter(Boolean)
    .join(" · ");
  // Anillo: el progreso de lo que está bajando, entre todas.
  const r = 17;
  const c = 2 * Math.PI * r;

  return (
    <div ref={ref} className="relative size-9 flex-shrink-0">
      {/* Como la lupa: círculo de cristal de 36 px; el anillo es el progreso. */}
      <div
        data-glass-host=""
        className="group absolute inset-0 flex items-center justify-center overflow-hidden rounded-full bg-bg-hover/40 ring-1 ring-white/8 transition-[box-shadow] duration-200 hover:ring-white/20"
      >
        <HubGlass tint={0.3} blur={1.5} />
      </div>
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-label={
          active.length > 0
            ? t("online.downloadsActive", { count: active.length, pct: Math.floor(pct * 100) })
            : t("online.downloadsLabel")
        }
        aria-expanded={open}
        aria-haspopup="dialog"
        className={`relative flex size-9 items-center justify-center rounded-full transition-colors ${open ? "text-text-primary" : "text-text-secondary hover:text-text-primary"}`}
      >
        {active.length > 0 && (
          <svg viewBox="0 0 36 36" className="absolute inset-0 size-9 -rotate-90" aria-hidden>
            <circle
              cx="18"
              cy="18"
              r={r}
              fill="none"
              stroke="var(--color-accent)"
              strokeWidth={2}
              strokeLinecap="round"
              strokeDasharray={c}
              strokeDashoffset={c * (1 - pct)}
              className="transition-[stroke-dashoffset] duration-700"
            />
          </svg>
        )}
        {active.length > 0 ? (
          <Download className="size-[17px]" strokeWidth={1.8} aria-hidden />
        ) : (
          <Check className="size-[17px] text-accent" strokeWidth={2.2} aria-hidden />
        )}
        {active.length > 1 && (
          <span
            aria-hidden
            className="absolute -top-1 -right-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-accent px-1 text-[10px] font-bold leading-none text-bg-base"
          >
            {active.length}
          </span>
        )}
      </button>
      {isMobile ? (
        // En el móvil, la hoja de abajo (como los menús del reproductor):
        // de borde a borde, con el pulgar y sin taparse con la barra.
        // Al body: dentro de la cabecera la tapaba la barra de pestañas.
        createPortal(
          <BottomSheet open={open} title={t("online.downloadsLabel")} onClose={() => setOpen(false)}>
            <div className="px-4 pb-[max(1rem,env(safe-area-inset-bottom))]">
              <p className="mb-2 text-xs text-white/55">{summary}</p>
              <DownloadProgress onOpen={() => setOpen(false)} />
            </div>
          </BottomSheet>,
          document.body,
        )
      ) : (
        <AnimatePresence>
          {open && (
            <m.div
              role="dialog"
              aria-label={t("online.downloadsLabel")}
              initial={{ opacity: 0, y: -4, scale: 0.98 }}
              animate={{ opacity: 1, y: 0, scale: 1 }}
              exit={{ opacity: 0, y: -4, scale: 0.98 }}
              transition={{ duration: 0.12 }}
              // Como el menú del avatar: sin borde, fondo oscuro y desenfocado.
              className="absolute right-0 top-full z-50 mt-2 w-[400px] rounded-3xl bg-neutral-900/85 p-4 text-white shadow-2xl backdrop-blur-xl backdrop-saturate-150"
            >
              <div className="mb-2 flex items-baseline justify-between gap-3">
                <p className="text-sm font-semibold">{t("online.downloadsLabel")}</p>
                <p className="text-xs text-white/55">{summary}</p>
              </div>
              <DownloadProgress onOpen={() => setOpen(false)} />
            </m.div>
          )}
        </AnimatePresence>
      )}
    </div>
  );
}
