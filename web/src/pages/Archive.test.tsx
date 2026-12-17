import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import "@/i18n";
import Archive from "./Archive";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({
  api: { searchOnline: vi.fn(), getOnlineHome: vi.fn().mockResolvedValue({ rails: [], lists: [] }) },
}));

function renderAt(url: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <Archive />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("Descubrir", () => {
  it("busca en los add-ons y enlaza lo que ya tienes a tu biblioteca", async () => {
    vi.mocked(api.searchOnline).mockResolvedValue([
      { id: "tt1", type: "movie", title: "The Matrix", source: "local", local_id: "item-1" },
      { id: "tt2", type: "series", title: "Matrix serie", source: "online" },
    ]);
    renderAt("/archive?q=matrix");

    const cards = await screen.findAllByTestId("online-card");
    expect(api.searchOnline).toHaveBeenCalledWith("matrix", "en", expect.any(AbortSignal));
    expect(cards[0]).toHaveAttribute("href", "/movies/item-1");
    expect(cards[1]).toHaveAttribute("href", "/online/series/tt2");
  });

  it("sin texto enseña las tendencias en vez de una pantalla vacía", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValueOnce({
      rails: [{ id: "trending", items: [{ id: "tt9", type: "movie", title: "De moda", source: "online" }] }],
      lists: [],
    });
    renderAt("/archive");
    expect(await screen.findByText(/Tendencias|Trending/)).toBeInTheDocument();
    expect(await screen.findAllByTestId("online-card")).toHaveLength(1);
    expect(api.searchOnline).not.toHaveBeenCalled();
  });

  it("sin texto no pregunta a nadie; al escribir, sí", async () => {
    vi.mocked(api.searchOnline).mockResolvedValue([]);
    renderAt("/archive");
    expect(api.searchOnline).not.toHaveBeenCalled();

    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "dune" } });
    expect(await screen.findByText(/Sin resultados|No results/)).toBeInTheDocument();
    expect(api.searchOnline).toHaveBeenCalledWith("dune", "en", expect.any(AbortSignal));
  });
});
