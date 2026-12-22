import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import { api } from "@/api/client";
import { VideoPlayer } from "./VideoPlayer";

describe("VideoPlayer", () => {
  let position = 0;

  beforeEach(() => {
    vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined);
    vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(() => {});
    // Como el navegador: load() deja la posición en 0 al momento, sin "pause".
    vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {
      position = 0;
    });
  });
  afterEach(() => vi.restoreAllMocks());

  function open() {
    const save = vi.spyOn(api, "updateProgress").mockResolvedValue(undefined as never);
    const { container, unmount } = render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter>
          <VideoPlayer
            itemId="it-1"
            masterPlaylistUrl=""
            directUrl="/v.mp4"
            playbackMethod="direct_play"
            sessionToken=""
            title="Peli"
            onClose={() => {}}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    const video = container.querySelector("video")!;
    // El arranque también llama a load(): la posición se fija después.
    position = 95;
    Object.defineProperty(video, "currentTime", { configurable: true, get: () => position, set: () => {} });
    return { save, video, unmount };
  }

  it("al cerrar guarda dónde iba, antes de soltar el vídeo", () => {
    const { save, unmount } = open();
    unmount();
    expect(save).toHaveBeenCalledWith("it-1", { position_ticks: 950_000_000 }, { keepalive: true });
  });

  it("al cerrar tras el final no guarda posición: desmarcaría el visto", () => {
    const { save, video, unmount } = open();
    Object.defineProperty(video, "ended", { configurable: true, value: true });
    unmount();
    expect(save).not.toHaveBeenCalled();
  });
});
