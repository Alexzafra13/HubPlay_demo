import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, Download, Sparkles } from "lucide-react";
import type { DownloadCheck, StreamCandidate } from "@/api/types";
import { ApiError } from "@/api/types";
import { useCheckOnlineDownload, useOnlineStreams, useStartOnlineDownload } from "@/api/hooks/online";
import { Sheet } from "@/components/common";
import { languageLabel } from "@/components/player/audioTracks";
import { formatBytes } from "@/utils/formatBytes";
import { useAudioLang } from "./audioLang";
import {
  TIERS,
  hasAudio,
  healthOf,
  isCam,
  recommend,
  sortForDownload,
  tierOf,
  type Health,
  type QualityTier,
} from "./downloadChoice";

const tierStyle: Record<QualityTier, string> = {
  "4k": "bg-gradient-to-br from-amber-300 to-amber-500 text-black",
  "1080p": "bg-accent text-bg-base",
  "720p": "bg-white/85 text-black",
  sd: "bg-white/15 text-white/80",
};

const healthDots: Record<Health, number> = { fast: 3, good: 3, ok: 2, slow: 1 };
const healthColor: Record<Health, string> = {
  fast: "bg-emerald-400",
  good: "bg-emerald-400",
  ok: "bg-amber-300",
  slow: "bg-red-400",
};

function TierBadge({ c }: { c: StreamCandidate }) {
  const { t } = useTranslation();
  const tier = isCam(c) ? "sd" : tierOf(c);
  return (
    <span
      className={`flex h-12 w-14 shrink-0 flex-col items-center justify-center rounded-xl text-[13px] font-extrabold leading-none tracking-tight ${tierStyle[tier]}`}
    >
      {isCam(c) ? "CAM" : t(`online.tier.${tier}`)}
      {c.quality?.hdr && !isCam(c) && <span className="mt-1 text-[9px] font-bold opacity-80">{c.quality.hdr}</span>}
    </span>
  );
}

// Una fuente: calidad bien visible, lo que dice su nombre (origen, códec,
// audio), el idioma del audio solo si está confirmado, peso y velocidad.
// Lo que pasó al comprobarla: comprobando, no cuadra (con lo que trae) o no
// se pudo comprobar.
type CheckState = { key: string; phase: "checking" } | { key: string; phase: "mismatch"; got: DownloadCheck } | { key: string; phase: "failed"; reason: string };

function SourceRow({
  c,
  locale,
  onPick,
  onForce,
  onCancelCheck,
  busy,
  highlight,
  check,
}: {
  c: StreamCandidate;
  locale: "es" | "en";
  onPick: () => void;
  onForce: () => void;
  onCancelCheck: () => void;
  busy: boolean;
  highlight?: boolean;
  check?: CheckState;
}) {
  const { t } = useTranslation();
  const q = c.quality;
  const tech = [q?.source && !isCam(c) ? q.source : null, q?.codec, q?.audio].filter(Boolean).join(" · ");
  const audio = (c.audio_langs ?? []).map((l) => languageLabel(l, locale));
  const health = healthOf(c.seeders);
  return (
    <li
      className={`flex items-center gap-3 rounded-2xl p-3 ${highlight ? "bg-accent/10 ring-1 ring-accent/40" : "hover:bg-white/5"}`}
    >
      <TierBadge c={c} />
      <div className="min-w-0 flex-1">
        {highlight && (
          <p className="mb-0.5 flex items-center gap-1 text-[11px] font-semibold uppercase tracking-wide text-accent">
            <Sparkles className="size-3" aria-hidden />
            {t("online.recommended")}
          </p>
        )}
        <p className="truncate text-[15px] font-medium text-white">{tech || t("online.unknownQuality")}</p>
        <p className={`truncate text-xs ${audio.length ? "text-white/75" : "text-white/45"}`}>
          {audio.length ? t("online.audioIn", { langs: audio.join(", ") }) : t("online.audioUnknown")}
        </p>
        <div className="mt-1 flex items-center gap-2 text-xs text-white/60">
          {c.size ? <span className="font-semibold text-white/85">{formatBytes(c.size)}</span> : null}
          {c.torrent && (
            <span className="flex items-center gap-1" title={t("online.seeders", { count: c.seeders ?? 0 })}>
              <span className="flex gap-0.5" aria-hidden>
                {[0, 1, 2].map((i) => (
                  <span
                    key={i}
                    className={`size-1.5 rounded-full ${i < healthDots[health] ? healthColor[health] : "bg-white/15"}`}
                  />
                ))}
              </span>
              {t(`online.health.${health}`)}
            </span>
          )}
        </div>
        {isCam(c) && (
          <p className="mt-1 flex items-center gap-1 text-xs text-amber-300">
            <AlertTriangle className="size-3" aria-hidden />
            {t("online.camWarning")}
          </p>
        )}
        {c.release && (
          <p className="mt-1 truncate font-mono text-[10px] text-white/35" title={c.release}>
            {c.release}
          </p>
        )}
        {check?.phase === "checking" && (
          <p className="mt-1.5 text-xs text-white/70" role="status">
            {t("online.checking")}
          </p>
        )}
        {(check?.phase === "mismatch" || check?.phase === "failed") && (
          <div className="mt-2 rounded-xl bg-amber-300/10 p-2.5 text-xs text-amber-200" role="alert">
            <p className="flex items-start gap-1.5">
              <AlertTriangle className="mt-px size-3.5 shrink-0" aria-hidden />
              <span>
                {check.phase === "failed"
                  ? t("online.checkFailed", { reason: check.reason })
                  : [
                      !check.got.resolution_ok && check.got.resolution
                        ? t("online.checkResolution", { res: t(`online.tier.${check.got.resolution === "2160p" ? "4k" : check.got.resolution === "480p" ? "sd" : check.got.resolution}`) })
                        : null,
                      !check.got.lang_ok
                        ? t("online.checkAudio", {
                            langs: check.got.audio.map((l) => languageLabel(l, locale)).join(", ") || t("online.checkNoLang"),
                          })
                        : null,
                    ]
                      .filter(Boolean)
                      .join(" ")}
              </span>
            </p>
            <div className="mt-2 flex gap-2">
              <button type="button" onClick={onForce} className="rounded-full bg-white px-3 py-1.5 font-semibold text-black hover:bg-white/85">
                {t("online.downloadAnyway")}
              </button>
              <button type="button" onClick={onCancelCheck} className="rounded-full bg-white/10 px-3 py-1.5 font-medium text-white hover:bg-white/15">
                {t("online.pickAnother")}
              </button>
            </div>
          </div>
        )}
      </div>
      {c.torrent ? (
        <button
          type="button"
          disabled={busy || check?.phase === "checking"}
          onClick={onPick}
          aria-label={t("online.downloadThis")}
          className={`flex size-11 shrink-0 items-center justify-center rounded-full transition-colors disabled:opacity-50 ${highlight ? "bg-accent text-bg-base hover:bg-accent/85" : "bg-white text-black hover:bg-white/85"}`}
        >
          <Download className="size-5" aria-hidden />
        </button>
      ) : (
        <span className="w-16 shrink-0 text-right text-[11px] text-white/45">{t("online.downloadOnlyTorrents")}</span>
      )}
    </li>
  );
}

// Elegir de qué fuente descargar: por calidad (filtros con cuántas hay),
// en tu idioma si se quiere, y una recomendada arriba. Todas las fuentes,
// también de otros idiomas; por ahora solo se descargan torrents.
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
  const [tier, setTier] = useState<QualityTier | "all">("all");
  // De entrada solo las que confirman audio en tu idioma: las demás no
  // interesan casi nunca, y se ven con un botón.
  const [others, setOthers] = useState(false);

  const all = useMemo(() => sortForDownload(streams.data?.candidates ?? []), [streams.data]);
  const inLangList = all.filter((c) => hasAudio(c, lang));
  const pool = others ? all : inLangList;
  const hiddenOthers = all.length - inLangList.length;
  const best = useMemo(() => recommend(pool, lang), [pool, lang]);
  const counts = TIERS.map((x) => [x, pool.filter((c) => tierOf(c) === x).length] as const).filter(([, n]) => n > 0);
  const shown = pool.filter((c) => (tier === "all" || tierOf(c) === tier) && c !== best);
  const showBest = best && (tier === "all" || tierOf(best) === tier);
  const langName = languageLabel(lang, locale);

  const checkMut = useCheckOnlineDownload();
  const [check, setCheck] = useState<CheckState | null>(null);
  const download = (c: StreamCandidate) =>
    start.mutate({ type, id, key: c.key }, { onSuccess: (job) => (onStarted(job.id), onClose()) });
  // Antes de bajar, se mira el fichero: si no es lo que dice su nombre
  // (resolución, audio en tu idioma), se avisa y se elige. Sin poder
  // comprobar en este servidor, se descarga sin más.
  const pick = (c: StreamCandidate) => {
    setCheck({ key: c.key, phase: "checking" });
    checkMut.mutate(
      { key: c.key, lang, resolution: c.quality?.resolution },
      {
        onSuccess: (got) => {
          if (got.lang_ok && got.resolution_ok) {
            setCheck(null);
            download(c);
          } else setCheck({ key: c.key, phase: "mismatch", got });
        },
        onError: (e) => {
          if (e instanceof ApiError && e.code === "CHECK_UNAVAILABLE") {
            setCheck(null);
            download(c);
          } else setCheck({ key: c.key, phase: "failed", reason: e instanceof ApiError ? e.message : String(e) });
        },
      },
    );
  };
  const rowProps = (c: StreamCandidate) => ({
    c,
    locale,
    onPick: () => pick(c),
    onForce: () => (setCheck(null), download(c)),
    onCancelCheck: () => setCheck(null),
    busy: start.isPending,
    check: check?.key === c.key ? check : undefined,
  });

  const chip = (active: boolean) =>
    `shrink-0 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors ${active ? "bg-white text-black" : "bg-white/10 text-white/80 hover:bg-white/15"}`;

  return (
    <Sheet isOpen={open} onClose={onClose} title={t("online.downloadTitle")} description={label} size="lg">
      {streams.isLoading && <p className="py-6 text-center text-sm text-text-muted">{t("online.searching")}</p>}
      {streams.data && all.length === 0 && (
        <p className="py-6 text-center text-sm text-text-muted">{t("online.noSources")}</p>
      )}
      {all.length > 0 && pool.length === 0 && (
        <p className="py-4 text-center text-sm text-white/70">{t("online.noneInLangToDownload", { lang: langName })}</p>
      )}
      {pool.length > 0 && (
        <div className="-mx-1 mb-3 flex gap-2 overflow-x-auto px-1 pb-1" role="group" aria-label={t("online.filterQuality")}>
          <button type="button" className={chip(tier === "all")} onClick={() => setTier("all")} aria-pressed={tier === "all"}>
            {t("online.tierAll", { count: pool.length })}
          </button>
          {counts.map(([x, n]) => (
            <button key={x} type="button" className={chip(tier === x)} onClick={() => setTier(x)} aria-pressed={tier === x}>
              {t(`online.tier.${x}`)} · {n}
            </button>
          ))}
        </div>
      )}
      {start.error && (
        <p className="mb-3 text-sm text-red-400" role="alert">
          {start.error instanceof ApiError ? start.error.message : t("online.downloadFailed")}
        </p>
      )}
      <ul className="-mx-3 flex flex-col gap-1">
        {showBest && best && (
          <SourceRow {...rowProps(best)} highlight />
        )}
        {shown.map((c) => (
          <SourceRow key={c.key} {...rowProps(c)} />
        ))}
      </ul>
      {hiddenOthers > 0 && (
        <button
          type="button"
          onClick={() => {
            setOthers((v) => !v);
            setTier("all");
          }}
          className="mt-3 w-full rounded-full bg-white/10 px-4 py-2.5 text-sm font-medium text-white/85 transition-colors hover:bg-white/15"
        >
          {others
            ? t("online.onlyInLangAgain", { lang: langName })
            : t("online.showOtherLangs", { count: hiddenOthers, lang: langName })}
        </button>
      )}
      {(streams.data?.dropped.no_disk ?? 0) > 0 && (
        <p className="mt-3 text-xs text-amber-300">{t("online.hiddenNoDisk", { count: streams.data?.dropped.no_disk })}</p>
      )}
      <p className="mt-4 text-xs text-text-muted">{t("online.downloadNote")}</p>
    </Sheet>
  );
}
