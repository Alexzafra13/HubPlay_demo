import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { X } from "lucide-react";
import { useAuthStore } from "@/store/auth";
import { NoSources } from "./NoSources";
import type { OnlineSource } from "./useOnlineSource";

/** Lo que se ve mientras no hay fuente: buscando, ninguna, cupo lleno… */
export function OnlineSourceStatus({
  source,
  title,
  onClose,
}: {
  source: OnlineSource;
  title: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="absolute inset-0 flex flex-col">
      <div className="flex items-center gap-3 px-4 py-3">
        <p className="min-w-0 flex-1 truncate text-sm font-semibold text-white">{title}</p>
        <button
          type="button"
          onClick={onClose}
          aria-label={t("common.close", { defaultValue: "Cerrar" })}
          className="flex size-9 shrink-0 items-center justify-center rounded-full text-white/80 hover:bg-white/10"
        >
          <X className="size-5" />
        </button>
      </div>
      <div className="flex flex-1 items-center justify-center">
        <StatusMessage source={source} />
      </div>
    </div>
  );
}

function StatusMessage({ source }: { source: OnlineSource }) {
  const { t } = useTranslation();
  const isAdmin = useAuthStore((s) => s.user?.role === "admin");
  const { phase, setPhase, streams, heavy, retry, convertAnyway } = source;
  const retryLabel = t("common.retry", { defaultValue: "Reintentar" });

  switch (phase.kind) {
    case "loading":
      return <p className="text-sm text-white/60">{t("online.searching", { defaultValue: "Buscando fuentes…" })}</p>;
    case "none": {
      const limited = streams?.limited ?? [];
      if (limited.length === 0) return <NoSources streams={streams} isAdmin={isAdmin} onRetry={retry} />;
      return (
        <Message
          text={t("online.limited", {
            addon: limited.map((l) => l.addon).join(", "),
            seconds: Math.max(...limited.map((l) => l.retry_in)),
          })}
        >
          <ActionButton onClick={retry}>{retryLabel}</ActionButton>
        </Message>
      );
    }
    case "busy":
      return (
        <Message text={t("online.torrentsBusy")}>
          <ActionButton onClick={() => setPhase({ kind: "trying", idx: phase.idx, why: "manual" })}>
            {retryLabel}
          </ActionButton>
        </Message>
      );
    case "exhausted":
      return (
        <Message text={t("online.allFailed", { defaultValue: "Ninguna fuente ha funcionado." })}>
          {heavy.length > 0 && (
            <>
              <p className="text-xs text-white/60">
                {t("online.convertAnywayDesc", {
                  count: heavy.length,
                  defaultValue: "Hay fuentes que habría que convertir, y este servidor no tiene GPU.",
                })}
              </p>
              <ActionButton onClick={convertAnyway}>
                {t("online.convertAnyway", { defaultValue: "Convertir igualmente (usa mucha CPU)" })}
              </ActionButton>
            </>
          )}
          <ActionButton onClick={retry}>{retryLabel}</ActionButton>
        </Message>
      );
    default:
      return null;
  }
}

function Message({ text, children }: { text: string; children: ReactNode }) {
  return (
    <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
      <p className="text-sm text-white/80">{text}</p>
      {children}
    </div>
  );
}

function ActionButton({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="rounded-full bg-white px-4 py-2 text-sm font-semibold text-black hover:bg-white/85"
    >
      {children}
    </button>
  );
}
