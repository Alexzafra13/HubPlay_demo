import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Volume2, VolumeX } from "lucide-react";
import type { HubTVSlot } from "@/api/types";
import { useUserPreference } from "@/api/hooks";
import { useNowTick } from "@/hooks/useNowTick";
import { TRAILERS_ENABLED_PREF_KEY } from "@/utils/playbackPrefs";
import { shouldSkipTrailer } from "@/utils/trailers";
import { clockLabel, promoLabel, secondsLeft } from "./broadcast";
import { NextBanner } from "./NextBanner";
import { PromoTrailer } from "./PromoTrailer";
import { TitleMark } from "./TitleMark";

// El hueco antes de un programa que empieza en punto, como en la tele:
// van pasando promos. Primero lo que viene y luego las películas de más
// tarde, cada una con su logo y su hora, y con el tráiler si lo hay (una
// vez cada uno; después, la imagen moviéndose despacio). No gasta nada
// en el servidor.

/** Lo que dura una promo sin tráiler. */
const CARD_MS = 12_000;
/** Con menos tiempo que esto no se empieza un tráiler. */
const MIN_TRAILER_S = 30;

function Promo({
  slot,
  first,
  filler,
  trailerKey: wanted,
  sound,
  onSound,
  onDone,
  chrome,
}: {
  slot: HubTVSlot;
  first: boolean;
  filler: HubTVSlot;
  trailerKey: string | null;
  sound: boolean;
  onSound: () => void;
  onDone: () => void;
  chrome: boolean;
}) {
  const { t, i18n } = useTranslation();
  const now = useNowTick(1_000);
  const minutes = Math.ceil(secondsLeft(filler, now) / 60);
  // Se decide al empezar la promo: uno en marcha no se corta.
  const [trailerKey] = useState(wanted);
  const [trailer, setTrailer] = useState<"off" | "loading" | "playing">(trailerKey ? "loading" : "off");
  const onTrailer = trailer === "playing";
  const label = t(`hubtv.${promoLabel(slot, first)}`);

  // Sin tráiler (o si no se pudo ver), la imagen un rato y a la siguiente.
  useEffect(() => {
    if (trailer !== "off") return;
    const id = setTimeout(onDone, CARD_MS);
    return () => clearTimeout(id);
  }, [trailer, onDone]);

  return (
    <>
      {slot.backdrop_url && (
        <img
          src={slot.backdrop_url}
          alt=""
          className="absolute inset-0 size-full animate-[hubtv-kenburns_30s_ease-in-out_infinite_alternate] object-cover opacity-70 motion-reduce:animate-none"
        />
      )}
      {trailerKey && trailer !== "off" && (
        <div className={`absolute inset-0 ${onTrailer ? "bg-black" : ""}`}>
          <PromoTrailer
            videoKey={trailerKey}
            sound={sound}
            onPlaying={() => setTrailer("playing")}
            onDone={() => (onTrailer ? onDone() : setTrailer("off"))}
          />
        </div>
      )}
      {onTrailer ? (
        <NextBanner slot={slot} label={label} visible={!chrome} />
      ) : (
        <>
          <div className="absolute inset-0 bg-gradient-to-r from-black/90 via-black/50 to-transparent" />
          <div className="absolute inset-0 flex max-w-3xl flex-col justify-center gap-3 px-6 big:gap-4 big:px-16">
            <span className="text-xs font-bold uppercase tracking-[0.25em] text-white/80 big:text-sm">{label}</span>
            <TitleMark slot={slot} />
            {slot.subtitle && <p className="text-white/80 big:text-lg">{slot.subtitle}</p>}
            <p className="flex items-baseline gap-3 big:gap-4">
              <span className="text-4xl font-bold tabular-nums text-white big:text-7xl">{clockLabel(slot.start, i18n.language)}</span>
              {first && minutes > 0 && <span className="text-white/70 big:text-lg">{t("hubtv.inMinutes", { count: minutes })}</span>}
            </p>
          </div>
        </>
      )}
      {onTrailer && (
        <button
          type="button"
          onClick={onSound}
          aria-label={sound ? t("playerControls.mute") : t("playerControls.unmute")}
          className="absolute bottom-4 right-4 flex size-10 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur hover:bg-black/60 big:bottom-6 big:right-6 big:size-11"
        >
          {sound ? <Volume2 className="size-5" /> : <VolumeX className="size-5" />}
        </button>
      )}
    </>
  );
}

export function ContinuityScreen({ filler, promos, chrome }: { filler: HubTVSlot; promos: HubTVSlot[]; /** Los mandos, a la vista. */ chrome: boolean }) {
  const [trailersEnabled] = useUserPreference<boolean>(TRAILERS_ENABLED_PREF_KEY, true);
  const [turn, setTurn] = useState(0);
  const [sound, setSound] = useState(false);
  const now = useNowTick(1_000);
  const next = useCallback(() => setTurn((n) => n + 1), []);

  const slot = promos[turn % promos.length] as HubTVSlot | undefined;
  // El tráiler, solo en la primera vuelta y si da tiempo a verlo.
  const playable =
    turn < promos.length &&
    slot?.trailer?.site === "YouTube" &&
    secondsLeft(filler, now) >= MIN_TRAILER_S &&
    !shouldSkipTrailer(!trailersEnabled);

  return (
    <div className="absolute inset-0 overflow-hidden bg-black">
      {slot && (
        <Promo
          key={turn}
          slot={slot}
          first={turn % promos.length === 0}
          filler={filler}
          trailerKey={playable ? slot.trailer!.key : null}
          sound={sound}
          onSound={() => setSound((s) => !s)}
          onDone={next}
          chrome={chrome}
        />
      )}
    </div>
  );
}
