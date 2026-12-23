// Ficha de un título de un amigo abierta desde el buscador: no está en la
// primera página de su biblioteca y aun así se tiene que ver.

import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router";
import "@/i18n";

const apiMock = vi.hoisted(() => ({
  listMyPeers: vi.fn(),
  browsePeerLibraries: vi.fn(),
  browsePeerItems: vi.fn(),
  getPeerItem: vi.fn(),
  getPeerItemProgress: vi.fn(),
}));
vi.mock("@/api/client", () => ({ api: apiMock }));
vi.mock("@/components/player", () => ({ VideoPlayer: () => null }));
vi.mock("@/hooks/useVibrantColors", () => ({ useVibrantColors: () => ({}) }));

import PeerItemDetail from "./PeerItemDetail";

const movie = (id: string, title: string) => ({ id, type: "movie", title });

function renderDetail(client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) {
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={["/peers/p1/libraries/l1/items/m77"]}>
        <Routes>
          <Route path="/peers/:peerId/libraries/:libraryId/items/:itemId" element={<PeerItemDetail />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  apiMock.listMyPeers.mockResolvedValue([]);
  apiMock.browsePeerLibraries.mockResolvedValue([]);
  apiMock.browsePeerItems.mockResolvedValue({ items: [movie("m1", "Primera")], total: 80 });
  apiMock.getPeerItemProgress.mockResolvedValue(null);
});

describe("PeerItemDetail", () => {
  it("encuentra un título que no está en la primera página", async () => {
    apiMock.getPeerItem.mockResolvedValue(movie("m77", "La setenta y siete"));
    renderDetail();
    expect(await screen.findByRole("heading", { name: "La setenta y siete" })).toBeInTheDocument();
    expect(apiMock.getPeerItem).toHaveBeenCalledWith("p1", "m77");
  });

  it("pinta al momento lo que ya estaba en la lista", () => {
    apiMock.getPeerItem.mockReturnValue(new Promise(() => {}));
    const client = new QueryClient();
    client.setQueryData(["me", "peers", "p1", "libraries", "l1", "items", 50], {
      items: [movie("m77", "De la lista")],
      total: 80,
    });
    renderDetail(client);
    expect(screen.getByRole("heading", { name: "De la lista" })).toBeInTheDocument();
  });
});
