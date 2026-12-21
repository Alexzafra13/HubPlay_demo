// HubPlay TV: al entrar se arranca lo que echan desde el segundo que
// toca, sin guardar progreso; en el hueco antes de un programa en punto,
// la continuidad; al acabar, se vuelve a sintonizar.

import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, act } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import i18n from "@/i18n";

const apiMock = vi.hoisted(() => ({ getHubTVNow: vi.fn() }));
vi.mock("@/api/client", () => ({ api: apiMock }));
vi.mock("@/pages/itemDetail/usePlayback", () => ({
  resolveAudioStreamIndex: vi.fn().mockResolvedValue(1),
  resolvePlayerSource: vi.fn().mockResolvedValue({
    playbackMethod: "direct_play", masterPlaylistUrl: null, directUrl: "/api/v1/stream/m1/direct", audioStreamIndex: 1, burnSubtitleIndex: -1,
  }),
}));
const playerProps = vi.hoisted(() => ({ last: null as Record<string, unknown> | null }));
vi.mock("@/components/player/VideoPlayer", () => ({
  VideoPlayer: (props: Record<string, unknown>) => {
    playerProps.last = props;
    return <div data-testid="player" />;
  },
}));

import { HubTVPlayer } from "./HubTVPlayer";

const channel = { id: "c1", name: "HubPlay Cine", number: 1, color: "#e50914" };
const movie = { start: "2027-03-10T21:00:00Z", end: "2027-03-10T23:00:00Z", kind: "movie" as const, item_id: "m1", title: "Origen", logo_url: "/img/logo" };

function renderPlayer() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <HubTVPlayer channel={channel} onClose={vi.fn()} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  await i18n.changeLanguage("es");
  apiMock.getHubTVNow.mockReset();
  playerProps.last = null;
});

describe("HubTVPlayer", () => {
  it("arranca a mitad, sin guardar progreso, con la mosca y el rótulo, como un canal", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 1800 });
    renderPlayer();
    await screen.findByTestId("player");
    expect(playerProps.last?.itemId).toBe("m1");
    expect(playerProps.last?.reportProgress).toBe(false);
    expect(playerProps.last?.startPosition as number).toBeGreaterThanOrEqual(1800);
    expect(screen.getByAltText("HubPlay TV")).toBeInTheDocument();
    expect(screen.getByText("Cine")).toBeInTheDocument();
    expect(screen.getByText("Ahora")).toBeInTheDocument();
    // Como un canal: no se ofrece verlo desde el principio.
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("al acabar vuelve a sintonizar lo siguiente", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    renderPlayer();
    await screen.findByTestId("player");
    apiMock.getHubTVNow.mockResolvedValue({ now: { ...movie, item_id: "m2" }, offset_s: 0 });
    await act(async () => (playerProps.last?.onEnded as () => void)());
    await waitFor(() => expect(playerProps.last?.itemId).toBe("m2"));
  });

  it("en el hueco, la continuidad con lo que viene", async () => {
    apiMock.getHubTVNow.mockResolvedValue({
      now: { start: "2027-03-10T21:50:00Z", end: "2099-01-01T22:00:00Z", kind: "filler" },
      offset_s: 60,
      next: { ...movie, start: "2027-03-10T22:00:00Z" },
    });
    renderPlayer();
    expect(await screen.findByText("A continuación")).toBeInTheDocument();
    expect(screen.getByAltText("Origen")).toHaveAttribute("src", "/img/logo");
    expect(screen.queryByTestId("player")).toBeNull();
  });
});
