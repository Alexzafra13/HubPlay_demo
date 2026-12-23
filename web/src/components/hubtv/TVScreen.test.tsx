import { describe, it, expect, vi } from "vitest";
import { fireEvent, render } from "@testing-library/react";
import "@/i18n";
import { TVScreen } from "./TVScreen";

vi.mock("@/api/client", () => ({ api: { stopStreamSession: vi.fn().mockResolvedValue(undefined) } }));

const source = { playbackMethod: "direct_play" as const, masterPlaylistUrl: null, directUrl: "/api/v1/stream/m1/direct", audioStreamIndex: 1, burnSubtitleIndex: -1, qualities: [], quality: null };

function show(props: { onEnded?: () => void; onError?: () => void }) {
  const { container } = render(
    <TVScreen
      slot={{ start: "2027-03-10T21:00:00Z", end: "2027-03-10T23:00:00Z", kind: "movie", item_id: "m1", title: "Origen" }}
      channelName="HubPlay Cine"
      source={source}
      startPosition={0}
      skew={0}
      onEnded={vi.fn()}
      onPlaying={vi.fn()}
      onError={vi.fn()}
      chrome
      full={false}
      muted={false}
      onMuted={vi.fn()}
      {...props}
    />,
  );
  return container.querySelector("video")!;
}

describe("TVScreen", () => {
  it("avisa si el fichero no se puede leer en reproducción directa", () => {
    const onError = vi.fn();
    fireEvent.error(show({ onError }));
    expect(onError).toHaveBeenCalledTimes(1);
  });

  it("al acabar la franja (empiezan los créditos) funde a negro y pasa a lo siguiente, una vez", () => {
    const onEnded = vi.fn();
    const video = show({ onEnded });
    let paused = false;
    Object.defineProperty(video, "paused", { get: () => paused });
    video.pause = () => { paused = true; };
    const at = (s: number) => {
      video.currentTime = s;
      fireEvent.timeUpdate(video);
    };
    at(7190);
    expect(video.volume).toBe(1);
    expect(video.className).not.toContain("opacity-0");
    at(7199.25);
    expect(video.volume).toBe(0.5);
    expect(video.className).toContain("opacity-0");
    expect(onEnded).not.toHaveBeenCalled();
    at(7200.1);
    at(7200.4);
    expect(onEnded).toHaveBeenCalledTimes(1);
  });
});
