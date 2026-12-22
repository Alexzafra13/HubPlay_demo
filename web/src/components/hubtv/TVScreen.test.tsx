import { describe, it, expect, vi } from "vitest";
import { fireEvent, render } from "@testing-library/react";
import "@/i18n";
import { TVScreen } from "./TVScreen";

vi.mock("@/api/client", () => ({ api: { stopStreamSession: vi.fn().mockResolvedValue(undefined) } }));

describe("TVScreen", () => {
  it("avisa si el fichero no se puede leer en reproducción directa", () => {
    const onError = vi.fn();
    const { container } = render(
      <TVScreen
        slot={{ start: "2027-03-10T21:00:00Z", end: "2027-03-10T23:00:00Z", kind: "movie", item_id: "m1", title: "Origen" }}
        channelName="HubPlay Cine"
        source={{ playbackMethod: "direct_play", masterPlaylistUrl: null, directUrl: "/api/v1/stream/m1/direct", audioStreamIndex: 1, burnSubtitleIndex: -1 }}
        startPosition={0}
        skew={0}
        onEnded={vi.fn()}
        onPlaying={vi.fn()}
        onError={onError}
        chrome
        full={false}
        muted={false}
        onMuted={vi.fn()}
      />,
    );
    fireEvent.error(container.querySelector("video")!);
    expect(onError).toHaveBeenCalledTimes(1);
  });
});
