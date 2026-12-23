import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useEventStream } from "@/hooks/useEventStream";
import { queryKeys } from "../queryKeys";

// useScanProgress — subscribes to /api/v1/events (the existing SSE
// stream that already fans every `library.scan.*` event to the
// browser) and exposes the live state of every active scan as a
// Map keyed by library_id. The admin "/libraries" page renders a
// banner per active row from this map; consumers that don't care
// just don't import the hook.
//
// Lifecycle: connection opens on mount, closes on unmount. While
// connected we replay nothing — the banner shows up only once a
// new started/progress event arrives, which matches the operator's
// mental model (they pressed "Scan" → banner appears).

export interface ScanProgress {
  libraryId: string;
  libraryName: string;
  scanned: number;
  currentPath?: string;
  startedAt: number; // ms epoch
}

interface ScanEventData {
  library_id?: string;
  library_name?: string;
  scanned?: number;
  current_path?: string;
}

export function useScanProgress(): Map<string, ScanProgress> {
  const queryClient = useQueryClient();
  const [scans, setScans] = useState<Map<string, ScanProgress>>(new Map());

  const handleStart = (raw: string) => {
    const d = parseScanEvent(raw);
    if (!d?.library_id) return;
    const id = d.library_id;
    setScans((prev) =>
      new Map(prev).set(id, {
        libraryId: id,
        libraryName: d.library_name || "—",
        scanned: 0,
        startedAt: Date.now(),
      }),
    );
  };

  const handleProgress = (raw: string) => {
    const d = parseScanEvent(raw);
    if (!d?.library_id) return;
    const id = d.library_id;
    setScans((prev) => {
      const existing = prev.get(id);
      return new Map(prev).set(id, {
        libraryId: id,
        libraryName: d.library_name || existing?.libraryName || "—",
        scanned: d.scanned ?? existing?.scanned ?? 0,
        currentPath: d.current_path,
        startedAt: existing?.startedAt ?? Date.now(),
      });
    });
  };

  const handleComplete = (raw: string) => {
    const d = parseScanEvent(raw);
    if (!d?.library_id) return;
    const id = d.library_id;
    setScans((prev) => {
      const next = new Map(prev);
      next.delete(id);
      return next;
    });
    // El nº de elementos y lo que ocupa son los de antes de escanear.
    void queryClient.invalidateQueries({ queryKey: queryKeys.libraries });
    void queryClient.invalidateQueries({ queryKey: queryKeys.systemStorageDisks });
  };

  // Por el bus: comparte la conexión a /api/v1/events con el resto y
  // se reabre si el servidor la corta con 401.
  useEventStream("library.scan.started", handleStart);
  useEventStream("library.scan.progress", handleProgress);
  useEventStream("library.scan.completed", handleComplete);

  return scans;
}

function parseScanEvent(raw: string): ScanEventData | undefined {
  try {
    return (JSON.parse(raw) as { data?: ScanEventData }).data;
  } catch {
    return undefined; // Trama malformada: se ignora.
  }
}
