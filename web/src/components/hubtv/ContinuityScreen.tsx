import { useEffect, useEffectEvent, useState } from "react";
import { useTranslation } from "react-i18next";
import { Volume2, VolumeX } from "lucide-react";
import type { HubTVPremiere, HubTVSlot } from "@/api/types";
import { useUserPreference } from "@/api/hooks";
import { useNowTick } from "@/hooks/useNowTick";
import { TRAILERS_ENABLED_PREF_KEY } from "@/utils/playbackPrefs";
import { shouldSkipTrailer } from "@/utils/trailers";
import { clockLabel, dateLabel, gapItem, promoLabel, secondsLeft } from "./broadcast";
import { NextBanner } from "./NextBanner";
import { FULL_TUNE_MS } from "./useIdentMusic";
import { PromoTrailer } from "./PromoTrailer";
import { TitleMark } from "./TitleMark";
import { TonightBoard } from "./TonightBoard";

// El hueco antes de un programa que empieza en punto, como en la tele:
// van pasando promos. Primero lo que viene y luego las películas de más
// tarde, cada una con su logo y su hora, y con el tráiler si lo hay (una
// vez cada uno; después, la imagen moviéndose despacio). En los canales
// de cine se alternan con tráileres de estrenos, como antes de una
// película. No gasta nada en el servidor.

/** Lo que dura una promo sin tráiler. */
const CARD_MS = 12_000;
/** Con menos tiempo que esto ni se prueba un tráiler: duran unos 2 minutos
 *  y solo se ven los que caben enteros. */
const MIN_TRAILER_S = 90;

function SoundButton({ sound, onSound }: { sound: boolean; onSound: () => void }) {
  const { t } = useTranslation();
  return (
    <button
      type="button"
      onClick={onSound}
      aria-label={sound ? t("playerControls.mute") : t("playerControls.unmute")}
      className="absolute bottom-4 right-4 flex size-10 items-center justify-center rounded-full bg-black/40 text-white backdrop-blur hover:bg-black/60 big:bottom-6 big:right-6 big:size-11"
    >
      {sound ? <Volume2 className="size-5" /> : <VolumeX className="size-5" />}
    </button>
  );
}

/** El tráiler de un estreno. Hasta que arranca, el título sobre negro,
 *  como entre tráiler y tráiler en el cine; si no se puede ver, al
 *  siguiente. */
function Premiere({ premiere, endsBy, sound, onSound, onDone, chrome }: {
  premiere: HubTVPremiere;
  endsBy: number;
  sound: boolean;
  onSound: () => void;
  onDone: () => void;
  chrome: boolean;
}) {
  const { t, i18n } = useTranslation();
  const [playing, setPlaying] = useState(false);
  const label = premiere.in_theaters ? t("hubtv.inTheaters") : t("hubtv.comingSoon");
  const when = premiere.in_theaters ? undefined : dateLabel(premiere.release_date, i18n.language);
  return (
    <>
      <PromoTrailer videoKey={premiere.trailer.key} sound={sound} endsBy={endsBy} onPlaying={() => setPlaying(true)} onDone={onDone} />
      {playing ? (
        <>
          <NextBanner slot={premiere} label={label} when={when} visible={!chrome} />
          <SoundButton sound={sound} onSound={onSound} />
        </>
      ) : (
        <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-black px-6 text-center">
          <span className="text-xs font-bold uppercase tracking-[0.25em] text-white/80 big:text-sm">{label}</span>
          <TitleMark slot={premiere} />
        </div>
      )}
    </>
  );
}

function Promo({
  slot,
  first,
  filler,
  skew,
  trailerKey: wanted,
  endsBy,
  sound,
  onSound,
  onDone,
  chrome,
}: {
  slot: HubTVSlot;
  first: boolean;
  filler: HubTVSlot;
  skew: number;
  trailerKey: string | null;
  endsBy: number;
  sound: boolean;
  onSound: () => void;
  onDone: () => void;
  chrome: boolean;
}) {
  const { t, i18n } = useTranslation();
  const now = useNowTick(1_000);
  const minutes = Math.ceil(secondsLeft(filler, now - skew) / 60);
  // Se decide al empezar la promo: uno en marcha no se corta.
  const [trailerKey] = useState(wanted);
  const [trailer, setTrailer] = useState<"off" | "loading" | "playing">(trailerKey ? "loading" : "off");
  const onTrailer = trailer === "playing";
  const when = promoLabel(slot, first);
  const session = slot.session && t(`hubtv.session.${slot.session}`);
  // "A continuación · Cine de noche"; más tarde, el nombre solo.
  const label = !session ? t(`hubtv.${when}`) : when === "next" ? `${t("hubtv.next")} · ${session}` : session;

  // Sin tráiler (o si no se pudo ver), la imagen un rato y a la siguiente.
  const done = useEffectEvent(onDone);
  useEffect(() => {
    if (trailer !== "off") return;
    const id = setTimeout(() => done(), CARD_MS);
    return () => clearTimeout(id);
  }, [trailer]);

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
            endsBy={endsBy}
            onPlaying={() => setTrailer("playing")}
            onDone={() => (onTrailer ? onDone() : setTrailer("off"))}
          />
        </div>
      )}
      {onTrailer ? (
        <NextBanner slot={slot} label={label} when={clockLabel(slot.start, i18n.language)} visible={!chrome} />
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
      {onTrailer && <SoundButton sound={sound} onSound={onSound} />}
    </>
  );
}

export function ContinuityScreen({ channelName, filler, skew, promos, premieres, chrome }: {
  channelName: string;
  filler: HubTVSlot;
  /** Lo que adelanta este reloj al del canal (ms). */
  skew: number;
  promos: HubTVSlot[];
  premieres: HubTVPremiere[];
  /** Los mandos, a la vista. */
  chrome: boolean;
}) {
  const [trailersEnabled] = useUserPreference<boolean>(TRAILERS_ENABLED_PREF_KEY, true);
  const [sound, setSound] = useState(false);
  const pick = (turn: number) => ({
    turn,
    ...gapItem(turn, promos, premieres, filler.start, secondsLeft(filler, Date.now() - skew) >= MIN_TRAILER_S),
  });
  // Lo que se ve queda fijado al empezar: si los estrenos llegan a mitad
  // no cambian lo que hay en pantalla.
  const [current, setCurrent] = useState(() => pick(0));
  const next = () => setCurrent(pick(current.turn + 1));
  const { turn, item, withTrailer } = current;

  // Los tráileres acaban antes que el hueco; si viene una cita, antes de
  // su presentación.
  const endsBy = new Date(filler.end).getTime() + skew - (promos[0]?.session ? FULL_TUNE_MS : 0);
  const shared = { endsBy, sound, onSound: () => setSound((s) => !s), onDone: next, chrome };
  return (
    <div className="absolute inset-0 overflow-hidden bg-black">
      {item && "premiere" in item && <Premiere key={turn} premiere={item.premiere} {...shared} />}
      {item && "board" in item && (
        <TonightBoard key={turn} slots={item.board} tonight={item.tonight} channelName={channelName} onDone={next} />
      )}
      {item && "promo" in item && (
        <Promo
          key={turn}
          slot={item.promo}
          first={item.first}
          filler={filler}
          skew={skew}
          trailerKey={withTrailer && item.promo.trailer?.site === "YouTube" && !shouldSkipTrailer(!trailersEnabled) ? item.promo.trailer.key : null}
          {...shared}
        />
      )}
    </div>
  );
}
