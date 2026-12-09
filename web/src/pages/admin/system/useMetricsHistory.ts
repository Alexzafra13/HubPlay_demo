import { useEffect, useRef, useState } from "react";
import type { SystemStats } from "@/api/types";

export interface MetricsSample {
  ts: number;
  sessions: number;
  memMb: number;
  cpuPercent: number;
  ramPercent: number;
}

const MAX_SAMPLES = 120; // ≈ 1 h at 30 s cadence

export function useMetricsHistory(
  stats: SystemStats | undefined,
  dataUpdatedAt: number,
): MetricsSample[] {
  const [samples, setSamples] = useState<MetricsSample[]>([]);
  const lastTsRef = useRef(0);

  useEffect(() => {
    if (!stats || dataUpdatedAt === 0 || dataUpdatedAt === lastTsRef.current) {
      return;
    }
    lastTsRef.current = dataUpdatedAt;
    setSamples((prev) => {
      const ramTotal = stats.host?.ram_total_bytes ?? 0;
      const ramUsed = stats.host?.ram_used_bytes ?? 0;
      const next = prev.concat({
        ts: dataUpdatedAt,
        sessions: stats.streaming.transcode_sessions_active,
        memMb: stats.runtime.memory_alloc_mb,
        cpuPercent: stats.host?.cpu_percent ?? 0,
        ramPercent:
          ramTotal > 0 ? Math.min(100, (ramUsed / ramTotal) * 100) : 0,
      });
      return next.length > MAX_SAMPLES ? next.slice(-MAX_SAMPLES) : next;
    });
  }, [stats, dataUpdatedAt]);

  return samples;
}

// ─── Page ──────────────────────────────────────────────────────────
