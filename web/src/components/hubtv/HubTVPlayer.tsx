import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { api } from "@/api/client";
import type { HubTVChannelNow, HubTVNow } from "@/api/types";
import { useAudioLang } from "@/components/online/audioLang";
import { useNowTick } from "@/hooks/useNowTick";
import {
  resolveAudioStreamIndex,
  resolvePlayerSource,
  type PlayerSourceInfo,
} from "@/pages/itemDetail/usePlayback";
import { bannerAt, secondsLeft } from "./broadcast";
import { TVScreen } from "./TVScreen";
import { ChannelBug } from "./ChannelBug";
import { ContinuityScreen } from "./ContinuityScreen";
import { LowerThird } from "./LowerThird";

// Ver un canal de HubPlay TV: se pregunta qué echan y por qué segundo va
// y se arranca ese programa desde ahí, como al encender la tele. Al
// acabar se vuelve a preguntar (lo siguiente). En el hueco antes de un
// programa en punto, la continuidad. Verlo aquí no guarda progreso.

interface Tuned extends HubTVNow {
  /** Cuándo se sintonizó (para el rótulo de entrada). */
  at: number;
  source: PlayerSourceInfo | null;
  startPosition: number;
}

export function HubTVPlayer({ channel, onClose }: { channel: HubTVChannelNow; onClose: () => void }) {
  const { t } = useTranslation();
  const preferredAudio = useAudioLang();
  // Cada sintonización es una petición nueva: al acabar un programa (o
  // el hueco de continuidad) se pide otra con lo que toque entonces.
  const [tuneCount, setTuneCount] = useState(0);
  const [failed, setFailed] = useState(false);
  const retune = () => {
    setFailed(false);
    setTuneCount((n) => n + 1);
  };
  const now = useNowTick(1_000);
  const {
    data: tuned,
    isError: error,
    refetch,
  } = useQuery({
    queryKey: ["hubtv", "tune", channel.id, tuneCount],
    queryFn: async (): Promise<Tuned> => {
      const asked = Date.now();
      const n = await api.getHubTVNow(channel.id);
      let source: PlayerSourceInfo | null = null;
      if (n.now.kind !== "filler" && n.now.item_id) {
        const audio = await resolveAudioStreamIndex(n.now.item_id, preferredAudio);
        source = await resolvePlayerSource(n.now.item_id, audio, -1);
      }
      // Lo que tardó en contestar también ha pasado en el canal.
      return { ...n, at: Date.now(), source, startPosition: n.offset_s + (Date.now() - asked) / 1000 };
    },
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });

  // Encima de la página: sin su barra de scroll al lado (en el móvil se veía).
  useEffect(() => {
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = prev;
    };
  }, []);

  // La continuidad acaba a su hora: se sintoniza lo siguiente.
  useEffect(() => {
    if (!tuned || tuned.now.kind !== "filler") return;
    const ms = Math.max(0, new Date(tuned.now.end).getTime() - Date.now()) + 500;
    const id = setTimeout(() => setTuneCount((n) => n + 1), ms);
    return () => clearTimeout(id);
  }, [tuned]);

  if (error || failed) {
    return (
      <div className="fixed inset-0 z-50 flex flex-col items-center justify-center gap-4 bg-black text-white">
        <p>{t("hubtv.tuneError")}</p>
        <div className="flex gap-3">
          <button type="button" onClick={() => {
              setFailed(false);
              void refetch();
            }} className="rounded-full bg-white/15 px-5 py-2 font-semibold hover:bg-white/25">
            {t("common.retry")}
          </button>
          <button type="button" onClick={onClose} className="rounded-full px-5 py-2 text-white/80 hover:text-white">
            {t("common.close")}
          </button>
        </div>
      </div>
    );
  }
  if (!tuned) {
    return <div className="fixed inset-0 z-50 bg-black" aria-busy="true" />;
  }

  const { now: slot, next } = tuned;
  // Como la tele: lo que se ve no se rotula; solo se anuncia la
  // película que viene (la de la tarde o la noche).
  const banner = bannerAt((now - tuned.at) / 1000, secondsLeft(slot, now), next?.kind === "movie") === "next" ? "next" : null;

  return (
    <>
      {slot.kind === "filler" || !tuned.source ? (
        <div className="fixed inset-0 z-50">
          <ContinuityScreen filler={slot} next={next} />
          <button
            type="button"
            onClick={onClose}
            aria-label={t("common.close")}
            className="absolute left-5 top-5 rounded-full bg-black/40 p-2.5 text-white backdrop-blur hover:bg-black/60"
          >
            <svg className="size-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} aria-hidden>
              <path strokeLinecap="round" strokeLinejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>
      ) : (
        <TVScreen
          key={slot.item_id}
          slot={slot}
          channelName={channel.name}
          source={tuned.source}
          startPosition={tuned.startPosition}
          onEnded={retune}
          onClose={onClose}
          onError={() => setFailed(true)}
        />
      )}
      <div className="pointer-events-none fixed inset-0 z-[60]">
        <ChannelBug />
        {slot.kind !== "filler" && <LowerThird banner={banner} now={slot} next={next} />}
      </div>
    </>
  );
}
