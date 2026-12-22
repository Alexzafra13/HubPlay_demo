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
import { Ident } from "./Ident";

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

// La cortinilla dura al menos esto, y hasta que el vídeo ya se ve.
const IDENT_MS = 2_500;
// Deslizar en vertical al menos esto cambia de canal (móvil).
const SWIPE_PX = 70;

export function HubTVPlayer({
  channel,
  channels = [],
  onSwitch,
  onClose,
}: {
  channel: HubTVChannelNow;
  /** Los canales de HubPlay TV, para cambiar con ↑/↓ o deslizando. */
  channels?: HubTVChannelNow[];
  onSwitch?: (c: HubTVChannelNow) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const preferredAudio = useAudioLang();
  // Cada sintonización es una petición nueva: al acabar un programa (o
  // el hueco de continuidad) se pide otra con lo que toque entonces.
  const [tuneCount, setTuneCount] = useState(0);
  const [failed, setFailed] = useState(false);
  // Cortinilla: desde cuándo, y qué programa ya se está viendo.
  const [identSince, setIdentSince] = useState(() => Date.now());
  const [playingKey, setPlayingKey] = useState<string | null>(null);
  const retune = () => {
    setFailed(false);
    setIdentSince(Date.now());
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

  // Zapping entre los canales de HubPlay TV: ↑/↓ o deslizar en vertical.
  useEffect(() => {
    if (!onSwitch || channels.length < 2) return;
    const at = channels.findIndex((c) => c.id === channel.id);
    const go = (step: number) => onSwitch(channels[(at + step + channels.length) % channels.length]);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "ArrowUp" || e.key === "PageUp") go(-1);
      if (e.key === "ArrowDown" || e.key === "PageDown") go(1);
    };
    let startY: number | null = null;
    const onStart = (e: TouchEvent) => {
      startY = e.touches.length === 1 ? e.touches[0].clientY : null;
    };
    const onEnd = (e: TouchEvent) => {
      if (startY === null) return;
      const dy = e.changedTouches[0].clientY - startY;
      if (Math.abs(dy) >= SWIPE_PX) go(dy < 0 ? 1 : -1);
      startY = null;
    };
    window.addEventListener("keydown", onKey);
    window.addEventListener("touchstart", onStart, { passive: true });
    window.addEventListener("touchend", onEnd);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("touchstart", onStart);
      window.removeEventListener("touchend", onEnd);
    };
  }, [channels, channel.id, onSwitch]);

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
    return (
      <div className="fixed inset-0 z-50" aria-busy="true">
        <Ident channel={channel} />
      </div>
    );
  }

  const { now: slot, next } = tuned;
  const key = `${tuneCount}:${slot.item_id ?? "filler"}`;
  const playing = slot.kind === "filler" || !tuned.source || playingKey === key;
  const identOn = !playing || now - identSince < IDENT_MS;
  // Como la tele: lo que se ve no se rotula; solo se anuncia la
  // película que viene (la de la tarde o la noche).
  const banner = bannerAt((now - tuned.at) / 1000, secondsLeft(slot, now), next?.kind === "movie") === "next" ? "next" : null;

  return (
    <>
      {slot.kind === "filler" || !tuned.source ? (
        <div className="fixed inset-0 z-50">
          <ContinuityScreen filler={slot} promos={tuned.promos ?? (next ? [next] : [])} />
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
          onPlaying={() => setPlayingKey(key)}
          onClose={onClose}
          onError={() => setFailed(true)}
        />
      )}
      {identOn && (
        <div className="fixed inset-0 z-[55]">
          <Ident channel={channel} upcoming={slot.kind === "filler" ? undefined : slot.subtitle ? `${slot.title} · ${slot.subtitle}` : slot.title} />
        </div>
      )}
      {!identOn && (
        <div className="pointer-events-none fixed inset-0 z-[60]">
          <ChannelBug />
          {slot.kind !== "filler" && <LowerThird banner={banner} now={slot} next={next} />}
        </div>
      )}
    </>
  );
}
