import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import { api } from "@/api/client";
import { ApiError } from "@/api/types";
import { useOnlineStreams } from "@/api/hooks/online";
import { queryKeys } from "@/api/queryKeys";
import { sortByLanguage } from "./audioLang";
import { requestOf, type Phase } from "./onlinePhase";

/**
 * La fuente que se ve: pide la lista, prueba una tras otra y le pregunta al
 * servidor cómo se reproduce cada una. No toca el <video> (useSourceAttach).
 */
export function useOnlineSource({
  type,
  id,
  lang,
  startAt,
  preferBinge,
}: {
  type: string;
  id: string;
  lang: string;
  startAt?: number;
  preferBinge?: string;
}) {
  const { t } = useTranslation();
  const [phaseState, setPhase] = useState<Phase>({ kind: "loading" });

  // El orden se fija con el idioma al abrir: cambiarlo después no mueve
  // la fuente que suena.
  const [orderLang] = useState(lang);
  // "Ver en otros idiomas": sin el filtro de idiomas del servidor, también
  // al prepararla (no mira sus pistas).
  const [anyLang, setAnyLang] = useState(false);
  const qc = useQueryClient();
  const streams = useOnlineStreams(type, id, true, anyLang);
  const candidates = useMemo(() => {
    const byLang = sortByLanguage(streams.data?.candidates ?? [], orderLang);
    // Siguiente episodio: primero la misma release (mismo idioma y calidad).
    if (!preferBinge) return byLang;
    return [...byLang].sort((a, b) => Number(b.binge_group === preferBinge) - Number(a.binge_group === preferBinge));
  }, [streams.data, orderLang, preferBinge]);
  // Mientras carga, la fase sale de la lista: la primera fuente o ninguna.
  let phase = phaseState;
  if (phase.kind === "loading" && streams.isError) phase = { kind: "none" };
  else if (phase.kind === "loading" && streams.data)
    phase = candidates.length > 0 ? { kind: "trying", idx: 0, start: startAt && startAt > 1 ? startAt : undefined } : { kind: "none" };

  // Fuentes que el servidor (sin GPU) solo convierte si se pide: se
  // ofrecen al final. Ref para que next no cambie (y no reenganche el
  // vídeo) cada vez que se apunta una.
  const [heavy, setHeavy] = useState<string[]>([]);
  // Por qué se saltó la fuente anterior (sin pares, otro idioma): sin
  // esto parecía que la web no hacía nada durante 20 s.
  const [skipNote, setSkipNote] = useState<string | null>(null);
  // Alguna resultó no tener los idiomas elegidos: si no queda ninguna, se
  // ofrece verla en otro idioma en vez de dejarlo en nada.
  const [wrongLangSeen, setWrongLangSeen] = useState(false);
  // Sin ninguna en los idiomas elegidos que funcione, se pasa sola a las de
  // otros idiomas: con un botón se pulsaba "Reintentar" y se volvía a
  // probar la misma fuente muerta. Lo que suena lo dice el aviso de arriba.
  const [autoOther, setAutoOther] = useState(false);
  const otherLeft = (streams.data?.dropped.language ?? 0) > 0 || wrongLangSeen;
  if (!anyLang && otherLeft && (phase.kind === "none" || phase.kind === "exhausted")) {
    setAnyLang(true);
    setAutoOther(true);
    setPhase({ kind: "loading" });
  }
  const heavyRef = useRef<string[]>([]);

  // Pasa a la siguiente fuente (o se acaba la lista). at: el punto de la
  // película por el que iba, para seguir ahí y no volver al principio.
  // force: solo entre las que hay que convertir a mano.
  const next = useCallback(
    (from: number, at?: number, force?: boolean, why?: string) => {
      let i = from + 1;
      if (force) while (i < candidates.length && !heavyRef.current.includes(candidates[i].key)) i++;
      setPhase(
        i < candidates.length
          ? { kind: "trying", idx: i, start: at && at > 1 ? at : undefined, force, why }
          : { kind: "exhausted" },
      );
    },
    [candidates],
  );

  const langRef = useRef(lang);
  useEffect(() => {
    langRef.current = lang;
  }, [lang]);

  const { idx, play, audio: audioReq, start: startReq, force: forceReq, why: whyReq } = requestOf(phase);

  // Preguntar al servidor cómo se reproduce la fuente actual.
  useEffect(() => {
    if (idx < 0 || play) return;
    let cancelled = false;
    // El idioma por ref: al llegar los ajustes cambia y volvía a pedir la
    // misma fuente (que ya estaba en camino).
    const opts: { lang: string; audio?: number; start?: number; reencode?: 1; why?: string; any_lang?: 1; next?: string } = {
      lang: langRef.current,
    };
    if (whyReq) opts.why = whyReq;
    if (anyLang) opts.any_lang = 1;
    if (audioReq !== undefined) opts.audio = audioReq;
    if (startReq) opts.start = startReq;
    if (forceReq) opts.reencode = 1;
    const { key, torrent } = candidates[idx];
    // Si este torrent tarda, el servidor va abriendo el que se pediría después
    // (en un salto o al cambiar de audio, no: se quiere seguir en este).
    if (torrent && !forceReq && whyReq !== "salto" && whyReq !== "audio" && candidates[idx + 1]?.torrent) opts.next = candidates[idx + 1].key;
    api
      .addonPlay(key, opts, torrent)
      .then(
        (p) =>
          !cancelled && setPhase({ kind: "trying", idx, play: p, audio: audioReq, start: startReq, force: forceReq, why: whyReq }),
      )
      .catch((e: unknown) => {
        if (cancelled) return;
        if (e instanceof ApiError && e.code === "TORRENTS_BUSY") {
          setPhase({ kind: "busy", idx });
          return;
        }
        if (e instanceof ApiError && e.code === "NEEDS_TRANSCODE" && !heavyRef.current.includes(key)) {
          heavyRef.current = [...heavyRef.current, key];
          setHeavy(heavyRef.current);
        }
        const wrongLang = e instanceof ApiError && e.code === "WRONG_LANGUAGE";
        if (wrongLang) {
          setSkipNote(t("online.skippedLang", { detail: e.message }));
          setWrongLangSeen(true);
          // El servidor ya no la ofrece; la lista guardada sí: al volver a
          // abrir se pide otra (sin cambiar la que se está probando).
          void qc.invalidateQueries({ queryKey: queryKeys.onlineStreams(type, id), refetchType: "none" });
        }
        else if (e instanceof ApiError && /sin pares/.test(e.message)) setSkipNote(t("online.skippedNoPeers"));
        else setSkipNote(null);
        // Sin los idiomas que quiere el servidor: el log lo dice aparte.
        next(idx, startReq, forceReq, wrongLang ? "idioma" : "caida");
      });
    return () => {
      cancelled = true;
    };
  }, [idx, play, audioReq, startReq, forceReq, whyReq, candidates, next, t, anyLang, qc, type, id]);

  const clearSkipNote = useCallback(() => setSkipNote(null), []);
  // Las claves de las fuentes viven en la memoria del servidor: tras un
  // reinicio solo vale una lista nueva.
  const retry = () => void streams.refetch().then(() => setPhase({ kind: "loading" }));
  const convertAnyway = () => {
    const first = candidates.findIndex((c) => heavy.includes(c.key));
    if (first >= 0) setPhase({ kind: "trying", idx: first, force: true });
  };

  return {
    phase,
    setPhase,
    streams: streams.data,
    candidates,
    heavy,
    skipNote,
    clearSkipNote,
    autoOther,
    next,
    langRef,
    retry,
    convertAnyway,
  };
}

export type OnlineSource = ReturnType<typeof useOnlineSource>;
