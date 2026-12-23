import type { StreamInfo } from "../types";
import type { Http } from "../http";

export function playbackApi(h: Http) {
  return {
    // Libera el ffmpeg al cerrar el reproductor. keepalive para que
    // sobreviva al cierre de la pestaña; si se pierde, lo limpia el reaper.
    stopStreamSession: (itemId: string) => h.del(`/stream/${itemId}/session`, { keepalive: true }),

    getStreamInfo: (itemId: string) =>
      h.get<StreamInfo>(`/stream/${itemId}/info`),

    /** trackIndex es el índice absoluto del stream (ffmpeg 0:N). */
    subtitleTrackURL: (itemId: string, trackIndex: number) =>
      h.url(`/stream/${itemId}/subtitles/${trackIndex}`),
  };
}
