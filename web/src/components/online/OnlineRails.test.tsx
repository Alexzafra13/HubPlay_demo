import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import "@/i18n";
import { OnlineRails } from "./OnlineRails";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({ api: { getOnlineHome: vi.fn() } }));

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={qc}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>
  );
}

describe("OnlineRails", () => {
  it("pinta la etiqueta que manda el servidor y enlaza lo local a su ficha", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValue({
      rails: [
        {
          id: "trending",
          items: [
            { id: "tt1", type: "movie", title: "Dune", source: "local", local_id: "item-9" },
            // Mismo nombre que algo local, pero el servidor dice online: manda él.
            { id: "tt2", type: "series", title: "Dune", source: "online" },
          ],
        },
        { id: "top", items: [{ id: "tt3", type: "movie", title: "Otra", source: "online" }] },
      ],
    });
    render(wrap(<OnlineRails />));

    await screen.findAllByTestId("online-card");
    expect(screen.getByRole("heading", { name: /Tendencias|Trending/ })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: /Lo más visto|Most watched/ })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: /^(Nuevos|New)$/ })).toBeNull();

    const [local, online] = screen.getAllByTestId("online-card");
    expect(local).toHaveAttribute("href", "/movies/item-9");
    expect(within(local).getByTitle(/En tu biblioteca|In your library/)).toBeInTheDocument();
    expect(online).toHaveAttribute("href", "/online/series/tt2");
    expect(within(online).getByTitle("Online")).toBeInTheDocument();
  });

  it("sin add-ons de catálogos no pinta nada", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValue({ rails: [] });
    render(wrap(<OnlineRails />));
    await vi.waitFor(() => expect(screen.queryByRole("heading")).toBeNull());
    expect(screen.queryByTestId("online-card")).toBeNull();
  });
});

describe("OnlineCard", () => {
  it("si el póster no carga, pone la inicial en vez de la imagen rota", async () => {
    const { OnlineCard } = await import("./OnlineCard");
    const { container } = render(
      wrap(<OnlineCard title={{ id: "tt1", type: "movie", title: "Dune", source: "online", poster_url: "/x.jpg" }} />),
    );
    fireEvent.error(container.querySelector("img")!);
    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByText("D")).toBeInTheDocument();
  });
});
