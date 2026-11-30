import type { MediaStream, StreamSession } from "../types";
import type { Http } from "../http";

/** Sesiones de streaming y subtítulos de items locales. */
export function playbackApi(h: Http) {
  return {
    createStreamSession: (
      itemId: string,
      data?: {
        audio_stream_index?: number;
        subtitle_stream_index?: number;
        start_position_ticks?: number;
        max_video_bitrate?: number;
      },
    ) => h.post<StreamSession>(`/stream/${itemId}`, data ?? {}),

    // Libera el ffmpeg al cerrar el reproductor. keepalive para que
    // sobreviva al cierre de la pestaña; si se pierde, lo limpia el reaper.
    stopStreamSession: (itemId: string) => h.del(`/stream/${itemId}/session`, { keepalive: true }),

    getStreamInfo: (itemId: string) =>
      h.get<{ media_streams: MediaStream[]; playback_methods: string[] }>(`/stream/${itemId}/info`),

    /** URL WebVTT de un subtítulo embebido para un `<track>`. `trackIndex` es el índice absoluto (ffmpeg `0:N`). */
    subtitleTrackURL: (itemId: string, trackIndex: number) =>
      h.url(`/stream/${itemId}/subtitles/${trackIndex}`),
  };
}
