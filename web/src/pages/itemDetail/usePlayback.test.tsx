import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import "@/i18n";
import { api } from "@/api/client";
import { resolvePlayerSource, usePlayback } from "./usePlayback";

vi.mock("@/api/client", () => ({
  api: {
    getStreamInfo: vi.fn(),
    getItem: vi.fn(),
    getItemChildren: vi.fn().mockResolvedValue([]),
    stopStreamSession: vi.fn().mockResolvedValue(undefined),
  },
}));
vi.mock("@/components/online/audioLang", () => ({ useAudioLang: () => "" }));

const info = (method: "DirectPlay" | "DirectStream" | "Transcode") =>
  vi.mocked(api.getStreamInfo).mockResolvedValue({ method, default_audio: 0, profiles: ["1080p", "720p"] });

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.stopStreamSession).mockResolvedValue(undefined);
  vi.mocked(api.getItem).mockResolvedValue({ id: "peli", type: "movie" } as never);
});

describe("resolvePlayerSource", () => {
  it("el fichero tal cual si suena la pista que trae por defecto", async () => {
    info("DirectPlay");
    for (const audio of [-1, 0]) {
      expect(await resolvePlayerSource("peli", audio, -1)).toMatchObject({
        playbackMethod: "direct_play",
        directUrl: "/api/v1/stream/peli/direct",
      });
    }
  });

  // Un MP4 dual sonaba en inglés aunque se eligiera español.
  it("otra pista de un MP4 va por HLS: el navegador no sabe cambiarla", async () => {
    info("DirectPlay");
    expect(await resolvePlayerSource("peli", 1, -1)).toMatchObject({
      playbackMethod: "direct_stream",
      directUrl: null,
      masterPlaylistUrl: "/api/v1/stream/peli/master.m3u8?audio=1",
    });
  });

  it("en un canal, la misma conversión para todos", async () => {
    info("Transcode");
    expect(await resolvePlayerSource("peli", 1, -1, { shared: true })).toMatchObject({
      masterPlaylistUrl: "/api/v1/stream/peli/master.m3u8?audio=1&shared=1",
    });
  });
});

describe("elegir calidad", () => {
  it("convierte aunque el navegador sepa reproducir el fichero", async () => {
    info("DirectPlay");
    expect(await resolvePlayerSource("peli", -1, -1, { quality: "720p" })).toMatchObject({
      playbackMethod: "transcode",
      directUrl: null,
      masterPlaylistUrl: "/api/v1/stream/peli/master.m3u8?quality=720p",
      quality: "720p",
    });
  });

  it("si este vídeo no la tiene, automática", async () => {
    info("DirectPlay");
    expect(await resolvePlayerSource("peli", -1, -1, { quality: "4K" })).toMatchObject({
      playbackMethod: "direct_play",
      quality: null,
    });
  });
});

describe("usePlayback", () => {
  it("cambiar de audio conserva la calidad, y viceversa", async () => {
    info("DirectPlay");
    const { result } = renderHook(() => usePlayback({ pageItemId: "peli" }), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={new QueryClient()}>{children}</QueryClientProvider>
      ),
    });
    await act(() => result.current.handlePlay("peli"));
    await act(() => result.current.switchQuality("720p", 60));
    await act(() => result.current.switchAudioStream(1, 90));
    expect(result.current.playerInfo).toMatchObject({
      masterPlaylistUrl: "/api/v1/stream/peli/master.m3u8?audio=1&quality=720p",
      startPosition: 90,
    });
    await act(() => result.current.switchQuality(null, 120));
    expect(result.current.playerInfo).toMatchObject({
      playbackMethod: "direct_stream",
      masterPlaylistUrl: "/api/v1/stream/peli/master.m3u8?audio=1",
    });
  });

  it("al quitar un subtítulo quemado y volver al fichero, para la conversión", async () => {
    info("DirectPlay");
    const client = new QueryClient();
    const { result } = renderHook(() => usePlayback({ pageItemId: "peli" }), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    });
    await act(() => result.current.handlePlay("peli", { subtitle: { kind: "burn", index: 0 } }));
    await waitFor(() => expect(result.current.playerInfo?.playbackMethod).toBe("transcode"));
    expect(api.stopStreamSession).not.toHaveBeenCalled();

    await act(() => result.current.switchBurnSubtitle(-1, 90));
    expect(result.current.playerInfo).toMatchObject({ playbackMethod: "direct_play", startPosition: 90 });
    expect(api.stopStreamSession).toHaveBeenCalledWith("peli");
  });
});
