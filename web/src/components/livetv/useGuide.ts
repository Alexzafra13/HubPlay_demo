import { useCallback, useMemo } from "react";
import { useQueries, type UseQueryResult } from "@tanstack/react-query";
import { api } from "@/api/client";
import type { EPGProgram } from "@/api/types";
import { useNowTick } from "@/hooks/useNowTick";
import { useLiveTvPlayer } from "@/store/liveTvPlayer";

// La guía por partes: cada vista pide la de los canales que enseña y solo las
// horas que se ven. Con miles de canales la guía entera son varios MB, y
// leerla de golpe dejaba parado el Safari del iPhone.

export type Guide = Record<string, EPGProgram[]>;

const HOUR = 3_600_000;
/** La guía va en tramos fijos de estas horas: así un tramo ya pedido sirve
 *  aunque la hora avance o se vuelva a él. */
export const GUIDE_BLOCK_MS = 4 * HOUR;
/** Una guía cambia pocas veces al día: lo ya leído vale media hora. */
const FRESH_MS = 30 * 60_000;
const NOTHING: Guide = {};

/** Tramos que cubren de `from` a `to` (ms). */
export function guideBlocks(from: number, to: number): number[] {
  const blocks = [];
  for (let b = Math.floor(from / GUIDE_BLOCK_MS) * GUIDE_BLOCK_MS; b < to; b += GUIDE_BLOCK_MS) blocks.push(b);
  return blocks;
}

// Cada canal y tramo se guarda aparte, pero los que se piden a la vez van en
// una sola petición por tramo.
const waiting = new Map<number, { ids: Set<string>; guide: Promise<Guide> }>();

function loadGuide(channelId: string, block: number): Promise<EPGProgram[]> {
  let batch = waiting.get(block);
  if (!batch) {
    const ids = new Set<string>();
    // Un temporizador y no una microtarea: si falla, cada canal reintenta con
    // el suyo, y así también se juntan.
    const guide = new Promise((send) => setTimeout(send)).then(() => {
      waiting.delete(block);
      return api.getBulkSchedule([...ids], new Date(block).toISOString(), new Date(block + GUIDE_BLOCK_MS).toISOString());
    });
    batch = { ids, guide };
    waiting.set(block, batch);
  }
  batch.ids.add(channelId);
  return batch.guide.then((guide) => guide[channelId] ?? []);
}

/**
 * Guía de esos canales entre `from` y `to`, junto con `known` (la que ya se
 * tiene: la de HubPlay TV). Un canal sin entrada es que aún no ha llegado; con
 * la lista vacía, que no tiene guía.
 *
 * Viendo un canal a pantalla completa no se pide nada para lo que queda
 * detrás; `whileWatching` es para lo que sí se ve entonces.
 */
export function useGuide(
  channelIds: string[],
  { from, to }: { from: number; to: number },
  { known = NOTHING, whileWatching = false }: { known?: Guide; whileWatching?: boolean } = {},
): Guide {
  const watching = useLiveTvPlayer((s) => s.expanded && s.channel !== null);
  const enabled = whileWatching || !watching;
  const blocks = guideBlocks(from, to);
  const firstBlock = blocks[0];
  const blockCount = blocks.length;

  const parts = useMemo(() => {
    const ids = [...new Set(channelIds)].filter((id) => !known[id]);
    return ids.flatMap((id) =>
      Array.from({ length: blockCount }, (_, i) => ({ id, block: firstBlock + i * GUIDE_BLOCK_MS })),
    );
  }, [channelIds, known, firstBlock, blockCount]);

  const combine = useCallback(
    (results: UseQueryResult<EPGProgram[]>[]) => {
      const guide: Guide = {};
      results.forEach(({ data }, i) => {
        if (!data) return;
        const { id } = parts[i];
        const programs = guide[id] ?? [];
        guide[id] = programs;
        // El que cruza de un tramo a otro viene en los dos.
        for (const p of data) if (!programs.some((q) => q.id === p.id)) programs.push(p);
      });
      return guide;
    },
    [parts],
  );
  const loaded = useQueries({
    queries: parts.map(({ id, block }) => ({
      queryKey: ["guide", id, block],
      queryFn: () => loadGuide(id, block),
      staleTime: FRESH_MS,
      gcTime: FRESH_MS,
      enabled,
    })),
    combine,
  });
  return useMemo(() => ({ ...loaded, ...known }), [loaded, known]);
}

/** Lo que echan ahora y lo de después: de ahora a `hours` horas. */
export function useGuideNow(channelIds: string[], options?: { known?: Guide; whileWatching?: boolean; hours?: number }): Guide {
  const now = useNowTick(5 * 60_000);
  return useGuide(channelIds, { from: now, to: now + (options?.hours ?? 3) * HOUR }, options);
}
