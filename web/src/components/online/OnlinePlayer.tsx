import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import Hls from "hls.js";
import { SkipForward, X } from "lucide-react";
import { api } from "@/api/client";
import { useAuthStore } from "@/store/auth";
import type { AddonPlay, StreamCandidate } from "@/api/types";

// Sin datos en este tiempo, la fuente se da por muerta y se pasa a la
// siguiente: mejor que dejar al usuario mirando un spinner.
export const STALL_MS = 20_000;

type Phase =
  | { kind: "loading" }
  | { kind: "none" } // ningún add-on dio fuentes
  | { kind: "trying"; idx: number; play?: AddonPlay }
  | { kind: "exhausted" };

export function OnlinePlayer({
  type,
  id,
  title,
  onClose,
}: {
  type: string;
  /** Id de la película o del episodio ("tt0903747:1:1"). */
  id: string;
  title: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const isAdmin = useAuthStore((s) => s.user?.role === "admin");
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const [candidates, setCandidates] = useState<StreamCandidate[]>([]);
  const [phase, setPhase] = useState<Phase>({ kind: "loading" });

  // Pasa a la siguiente fuente (o se acaba la lista).
  const next = useCallback(
    (from: number) => setPhase(from + 1 < candidates.length ? { kind: "trying", idx: from + 1 } : { kind: "exhausted" }),
    [candidates.length],
  );

  useEffect(() => {
    let cancelled = false;
    api
      .getOnlineStreams(type, id)
      .then(({ candidates: c }) => {
        if (cancelled) return;
        setCandidates(c);
        setPhase(c.length > 0 ? { kind: "trying", idx: 0 } : { kind: "none" });
      })
      .catch(() => !cancelled && setPhase({ kind: "none" }));
    return () => {
      cancelled = true;
    };
  }, [type, id]);

  const idx = phase.kind === "trying" ? phase.idx : -1;
  const play = phase.kind === "trying" ? phase.play : undefined;

  // 1) Preguntar al servidor cómo se reproduce la fuente actual.
  useEffect(() => {
    if (idx < 0 || play) return;
    let cancelled = false;
    api
      .addonPlay(candidates[idx].key)
      .then((p) => !cancelled && setPhase({ kind: "trying", idx, play: p }))
      .catch(() => !cancelled && next(idx));
    return () => {
      cancelled = true;
    };
  }, [idx, play, candidates, next]);

  // 2) Engancharla al <video>; cualquier fallo o un atasco → la siguiente.
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !play) return;
    let hls: Hls | null = null;
    const fail = () => next(idx);
    const stall = window.setTimeout(fail, STALL_MS);
    const ok = () => window.clearTimeout(stall);
    video.addEventListener("loadeddata", ok);
    // hls.js antes que el HLS nativo (como useHls): el de Chrome no aguanta
    // la lista que crece mientras ffmpeg convierte y corta la reproducción.
    if (play.mode === "hls" && Hls.isSupported()) {
      const h = new Hls({
        // La lista es EVENT: sin esto hls.js la trata como directo y
        // empieza cerca del final de lo convertido, no al principio.
        startPosition: 0,
        backBufferLength: 90,
        // ffmpeg arranca en frío: el primer byte de un segmento tarda.
        fragLoadPolicy: {
          default: {
            maxTimeToFirstByteMs: 30000,
            maxLoadTimeMs: 120000,
            timeoutRetry: { maxNumRetry: 4, retryDelayMs: 1000, maxRetryDelayMs: 8000 },
            errorRetry: { maxNumRetry: 6, retryDelayMs: 1000, maxRetryDelayMs: 8000 },
          },
        },
      });
      let recovered = false;
      h.on(Hls.Events.ERROR, (_e, data) => {
        if (!data.fatal) return;
        // Un error de medio suele arreglarse reenganchando; una vez.
        if (data.type === Hls.ErrorTypes.MEDIA_ERROR && !recovered) {
          recovered = true;
          h.recoverMediaError();
          return;
        }
        fail();
      });
      h.loadSource(play.url);
      h.attachMedia(video);
      hls = h;
    } else {
      // Sin hls.js, el error del <video> es la única señal de fallo.
      video.addEventListener("error", fail);
      video.src = play.url;
    }
    void video.play().catch(() => {}); // el autoplay puede pedir un toque
    return () => {
      window.clearTimeout(stall);
      video.removeEventListener("loadeddata", ok);
      video.removeEventListener("error", fail);
      hls?.destroy();
      video.removeAttribute("src");
      video.load();
    };
  }, [play, idx, next]);

  const current = idx >= 0 ? candidates[idx] : undefined;

  return (
    <div className="fixed inset-0 z-[60] flex flex-col bg-black" role="dialog" aria-modal="true" aria-label={title}>
      <div className="flex items-center gap-3 px-4 py-3">
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-semibold text-white">{title}</p>
          {current && (
            <p className="truncate text-xs text-white/60" aria-live="polite">
              {t("online.sourceOf", {
                n: idx + 1,
                total: candidates.length,
                defaultValue: `Fuente ${idx + 1} de ${candidates.length}`,
              })}
              {" · "}
              {current.addon}
              {current.label && ` · ${current.label}`}
            </p>
          )}
        </div>
        {current && candidates.length > 1 && (
          <button
            type="button"
            onClick={() => next(idx)}
            className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-white/10 px-3 py-1.5 text-xs text-white hover:bg-white/20"
          >
            <SkipForward className="size-3.5" aria-hidden />
            {t("online.nextSource", { defaultValue: "Otra fuente" })}
          </button>
        )}
        <button
          type="button"
          onClick={onClose}
          aria-label={t("common.close", { defaultValue: "Cerrar" })}
          className="flex size-9 shrink-0 items-center justify-center rounded-full text-white/80 hover:bg-white/10"
        >
          <X className="size-5" />
        </button>
      </div>
      <div className="relative flex flex-1 items-center justify-center">
        {phase.kind === "trying" && (
          <video ref={videoRef} controls playsInline data-testid="online-video" className="size-full bg-black" />
        )}
        {phase.kind === "loading" && (
          <p className="text-sm text-white/60">{t("online.searching", { defaultValue: "Buscando fuentes…" })}</p>
        )}
        {phase.kind === "none" && (
          <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
            <p className="text-sm text-white/80">
              {t("online.noSources", { defaultValue: "Ninguna fuente de streaming tiene este título." })}
            </p>
            {isAdmin && (
              <Link to="/admin/sources" className="text-sm text-accent hover:underline">
                {t("online.addSource", { defaultValue: "Añadir fuente de streaming" })}
              </Link>
            )}
          </div>
        )}
        {phase.kind === "exhausted" && (
          <div className="flex max-w-sm flex-col items-center gap-3 px-6 text-center">
            <p className="text-sm text-white/80">
              {t("online.allFailed", { defaultValue: "Ninguna fuente ha funcionado." })}
            </p>
            <button
              type="button"
              onClick={() => setPhase({ kind: "trying", idx: 0 })}
              className="rounded-full bg-white px-4 py-2 text-sm font-semibold text-black hover:bg-white/85"
            >
              {t("common.retry", { defaultValue: "Reintentar" })}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
