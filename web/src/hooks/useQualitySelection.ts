import { useMemo, type RefObject } from "react";
import type { QualityLevel } from "@/components/player/playerControlsTypes";

interface UseQualitySelectionArgs {
  videoRef: RefObject<HTMLVideoElement | null>;
  hlsLevels: QualityLevel[];
  currentHlsLevel: number;
  setHlsLevel: (id: number) => void;
  qualities?: string[];
  quality?: string | null;
  onQualitySelected?: (quality: string | null, currentTimeSeconds: number) => void;
}

/**
 * De dónde sale el menú de calidad. Si el padre sabe reabrir el vídeo, de las
 * calidades del servidor: fijar una variante de la playlist no bajaba nada
 * cuando el vídeo se sirve copiado. Si no, de las variantes. -1 = automática.
 */
export function useQualitySelection({
  videoRef,
  hlsLevels,
  currentHlsLevel,
  setHlsLevel,
  qualities,
  quality,
  onQualitySelected,
}: UseQualitySelectionArgs) {
  const serverLevels = useMemo<QualityLevel[]>(
    () => (qualities ?? []).map((name, id) => ({ id, height: parseInt(name, 10), bitrate: 0, label: name })),
    [qualities],
  );

  if (!onQualitySelected) {
    return { qualityLevels: hlsLevels, currentQuality: currentHlsLevel, handleQualityChange: setHlsLevel };
  }
  return {
    qualityLevels: serverLevels,
    currentQuality: serverLevels.findIndex((l) => l.label === quality),
    handleQualityChange: (id: number) =>
      onQualitySelected(serverLevels[id]?.label ?? null, videoRef.current?.currentTime ?? 0),
  };
}
