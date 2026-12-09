// Series de amigos en la web: temporadas, episodios de la temporada
// abierta (la de "Seguir viendo" si viene) y reproducir un episodio.

import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";

const apiMock = vi.hoisted(() => ({ browsePeerItemChildren: vi.fn() }));
vi.mock("@/api/client", () => ({ api: apiMock }));

import { PeerSeriesEpisodes } from "./PeerSeriesEpisodes";

const children: Record<string, unknown[]> = {
  series: [
    { id: "s0", type: "season", title: "Especiales", season_number: 0 },
    { id: "s2", type: "season", title: "Temporada 2", season_number: 2 },
    { id: "s1", type: "season", title: "Temporada 1", season_number: 1 },
  ],
  s1: [{ id: "e1", type: "episode", title: "Piloto", season_number: 1, episode_number: 1 }],
  s2: [
    { id: "e22", type: "episode", title: "Segundo", season_number: 2, episode_number: 2 },
    { id: "e21", type: "episode", title: "Primero", season_number: 2, episode_number: 1 },
  ],
};

function renderEpisodes(initialSeason?: number) {
  const onPlay = vi.fn();
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <PeerSeriesEpisodes peerId="p1" seriesId="series" initialSeason={initialSeason} onPlayEpisode={onPlay} />
    </QueryClientProvider>,
  );
  return onPlay;
}

beforeEach(() => {
  apiMock.browsePeerItemChildren.mockReset();
  apiMock.browsePeerItemChildren.mockImplementation((_peer: string, id: string) =>
    Promise.resolve({ items: children[id] ?? [], total: 0 }),
  );
});

describe("PeerSeriesEpisodes", () => {
  it("abre la temporada 1 y deja los especiales al final", async () => {
    renderEpisodes();
    expect(await screen.findByText("Piloto")).toBeInTheDocument();
    const tabs = screen.getAllByRole("button", { pressed: false }).map((b) => b.textContent);
    expect(tabs).toEqual(["Temporada 2", "Especiales"]);
  });

  it("abre la temporada pedida, ordena y reproduce el episodio", async () => {
    const onPlay = renderEpisodes(2);
    const first = await screen.findByText("Primero");
    const titles = screen.getAllByText(/Primero|Segundo/).map((n) => n.textContent);
    expect(titles).toEqual(["Primero", "Segundo"]);
    fireEvent.click(first);
    expect(onPlay).toHaveBeenCalledWith(expect.objectContaining({ id: "e21" }));
  });

  it("cambia de temporada", async () => {
    renderEpisodes();
    await screen.findByText("Piloto");
    fireEvent.click(screen.getByRole("button", { name: "Temporada 2" }));
    expect(await screen.findByText("Segundo")).toBeInTheDocument();
  });
});
