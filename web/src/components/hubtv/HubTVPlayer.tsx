import { useCallback, useEffect, useEffectEvent, useRef, useState } from "react";
import { X } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { api } from "@/api/client";
import type { HubTVSlot, HubTVChannelNow, HubTVNow } from "@/api/types";
import { useAudioLang } from "@/components/online/audioLang";
import { useNowTick } from "@/hooks/useNowTick";
import {
  resolveAudioStreamIndex,
  resolvePlayerSource,
  type PlayerSourceInfo,
} from "@/pages/itemDetail/usePlayback";
import { announcesNext, clockLabel, secondsLeft } from "./broadcast";
import { TVScreen } from "./TVScreen";
import { ChannelBug } from "./ChannelBug";
import { ContinuityScreen } from "./ContinuityScreen";
import { NextBanner } from "./NextBanner";
import { FULL_TUNE_MS, useIdentMusic } from "./useIdentMusic";
import { usePremieres } from "./usePremieres";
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
const IDENT_MS = 3_000;
/** La de una cita ("Cine de noche"): hay que leer el nombre. */
const SESSION_IDENT_MS = 5_000;
/** Entrando más tarde que esto, la cita ya ha pasado. */
const SESSION_START_S = 60;
// Deslizar en vertical al menos esto cambia de canal (móvil).
const SWIPE_PX = 70;

// Los mandos se esconden solos.
const HIDE_MS = 3_000;

interface HubTVPlayerProps {
  channel: HubTVChannelNow;
  /** Los canales de HubPlay TV, para cambiar con ↑/↓ o deslizando. */
  channels?: HubTVChannelNow[];
  onSwitch?: (c: HubTVChannelNow) => void;
  onClose: () => void;
}

/** El marco de la tele: no se desmonta al cambiar de programa ni de
 *  canal, así que la pantalla completa se mantiene, y va entero en ella
 *  (vídeo, logo, avisos y cortinilla). */
export function HubTVPlayer(props: HubTVPlayerProps) {
  const { channel, onClose } = props;
  const { t } = useTranslation();
  const box = useRef<HTMLDivElement>(null);
  const [chrome, setChrome] = useState(true);
  const [full, setFull] = useState(false);
  // Aquí y no en el vídeo: silenciado sigue al cambiar de programa.
  const [muted, setMuted] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);

  const hideLater = useCallback(() => {
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setChrome(false), HIDE_MS);
  }, []);
  const wake = () => {
    setChrome(true);
    hideLater();
  };
  useEffect(() => {
    hideLater();
    return () => clearTimeout(timer.current);
  }, [hideLater]);

  // Encima de la página: sin su barra de scroll al lado (en el móvil se veía).
  useEffect(() => {
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = prev;
    };
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !document.fullscreenElement) onClose();
    };
    const onFs = () => setFull(!!document.fullscreenElement);
    window.addEventListener("keydown", onKey);
    document.addEventListener("fullscreenchange", onFs);
    return () => {
      window.removeEventListener("keydown", onKey);
      document.removeEventListener("fullscreenchange", onFs);
    };
  }, [onClose]);

  const toggleFull = () => {
    if (document.fullscreenElement) void document.exitFullscreen();
    else void box.current?.requestFullscreen();
  };

  return (
    <div ref={box} className="fixed inset-0 z-50 select-none bg-black" onPointerMove={wake} onClick={wake}>
      {/* Otro canal: se empieza de cero, con su cortinilla. */}
      <ChannelScreen key={channel.id} {...props} chrome={chrome} full={full} muted={muted} onMuted={setMuted} onToggleFull={document.fullscreenEnabled ? toggleFull : undefined} />
      <button
        type="button"
        onClick={onClose}
        aria-label={t("common.close")}
        className={`absolute right-4 top-4 z-30 flex size-10 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur transition-opacity duration-300 hover:bg-black/60 focus-visible:opacity-100 md:right-6 md:top-6 md:size-11 ${chrome ? "opacity-100" : "pointer-events-none opacity-0"}`}
      >
        <X className="size-5" />
      </button>
    </div>
  );
}

function ChannelScreen({
  channel,
  channels = [],
  onSwitch,
  onClose,
  chrome,
  full,
  muted,
  onMuted,
  onToggleFull,
}: HubTVPlayerProps & { chrome: boolean; full: boolean; muted: boolean; onMuted: (m: boolean) => void; onToggleFull?: () => void }) {
  const { t, i18n } = useTranslation();
  // Se piden al entrar para tenerlos cuando llegue la pausa.
  const premieres = usePremieres(channel.id);
  const preferredAudio = useAudioLang();
  // Cada sintonización es una petición nueva: al acabar un programa (o
  // el hueco de continuidad) se pide otra con lo que toque entonces.
  const [tuneCount, setTuneCount] = useState(0);
  const [failed, setFailed] = useState(false);
  // Cortinilla: desde cuándo, y qué programa ya se está viendo.
  const [identSince, setIdentSince] = useState(() => Date.now());
  const [playingKey, setPlayingKey] = useState<string | null>(null);
  // La cita que se está presentando, antes de que empiece y hasta que
  // se ve su vídeo.
  const [presented, setPresented] = useState<HubTVSlot | null>(null);
  const playTune = useIdentMusic(muted);
  // Lo siguiente, con su cortinilla y el corte de la sintonía.
  const retune = () => {
    setFailed(false);
    setPresented(null);
    setIdentSince(Date.now());
    setTuneCount((n) => n + 1);
    playTune("short");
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

  // La continuidad acaba a su hora: se sintoniza lo siguiente. Si es una
  // cita del canal, los últimos segundos son para presentarla con la
  // sintonía entera, y la película empieza en punto.
  const present = useEffectEvent((session: HubTVSlot) => {
    setPresented(session);
    playTune("full");
  });
  const gapOver = useEffectEvent((presenting: boolean) => {
    if (presenting) setTuneCount((n) => n + 1);
    else retune();
  });
  useEffect(() => {
    if (!tuned || tuned.now.kind !== "filler") return;
    const left = Math.max(0, new Date(tuned.now.end).getTime() - Date.now());
    const session = tuned.next?.session && left >= FULL_TUNE_MS ? tuned.next : null;
    const ids = [setTimeout(() => gapOver(session !== null), left + 500)];
    if (session) ids.push(setTimeout(() => present(session), left - FULL_TUNE_MS));
    return () => ids.forEach(clearTimeout);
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
      <div className="absolute inset-0 flex flex-col items-center justify-center gap-4 bg-black text-white">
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
  const slot = tuned?.now;
  const next = tuned?.next;
  const key = `${tuneCount}:${slot?.item_id ?? "filler"}`;
  const playing = tuned != null && (tuned.now.kind === "filler" || !tuned.source || playingKey === key);
  const opens = slot?.session && tuned!.offset_s < SESSION_START_S;
  const identOn = presented !== null || !playing || now - identSince < (opens ? SESSION_IDENT_MS : IDENT_MS);
  // Como la tele: lo que se ve no se rotula; solo se anuncia la película
  // que viene (la de la tarde o la noche). Con los mandos a la vista se
  // aparta: ahí está el botón de cerrar.
  const announce = tuned != null && next?.kind === "movie" && !chrome && announcesNext((now - tuned.at) / 1000, secondsLeft(tuned.now, now));

  return (
    <>
      {!tuned || !slot || (presented && slot.kind === "filler") ? null : slot.kind === "filler" || !tuned.source ? (
        <ContinuityScreen channelName={channel.name} filler={slot} promos={tuned.promos ?? (next ? [next] : [])} premieres={premieres} chrome={chrome} />
      ) : (
        <TVScreen
          key={slot.item_id}
          slot={slot}
          channelName={channel.name}
          source={tuned.source}
          startPosition={tuned.startPosition}
          onEnded={retune}
          onPlaying={() => {
            setPlayingKey(key);
            setPresented(null);
          }}
          onError={() => setFailed(true)}
          chrome={chrome}
          full={full}
          muted={muted}
          onMuted={onMuted}
          onToggleFull={onToggleFull}
        />
      )}
      {identOn ? (
        <div className="absolute inset-0 z-20">
          <Ident key={presented?.start ?? tuneCount} channel={channel} slot={presented ? presented : opens ? slot : slot && { ...slot, session: undefined }} />
        </div>
      ) : (
        <div className="pointer-events-none absolute inset-0 z-10">
          <ChannelBug />
          {next && slot?.kind !== "filler" && <NextBanner slot={next} label={t("hubtv.next")} when={clockLabel(next.start, i18n.language)} visible={announce} />}
        </div>
      )}
    </>
  );
}
