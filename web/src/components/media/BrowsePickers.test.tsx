import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";

const apiMock = vi.hoisted(() => ({
  getGenres: vi.fn(),
  getLibraries: vi.fn(),
}));
vi.mock("@/api/client", () => ({ api: apiMock }));

import { BrowsePickers } from "./BrowsePickers";

describe("BrowsePickers", () => {
  // Los géneros llegan en el idioma de los metadatos: se filtra con ese
  // nombre (la barra usaba una lista fija en inglés que no filtraba).
  it("ofrece los géneros del catálogo, los más usados primero, y filtra con su nombre", async () => {
    apiMock.getGenres.mockResolvedValue([
      { name: "Drama", count: 2 },
      { name: "Acción", count: 9 },
    ]);
    apiMock.getLibraries.mockResolvedValue([]);
    const onGenre = vi.fn();
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <BrowsePickers
          type="movie"
          genre=""
          onGenre={onGenre}
          onLibrary={() => {}}
        />
      </QueryClientProvider>,
    );

    fireEvent.click(
      await screen.findByRole("button", { name: /Género|Genre/ }),
    );
    const items = screen
      .getAllByRole("menuitemradio")
      .map((el) => el.textContent);
    expect(items.slice(1)).toEqual(["Acción", "Drama"]);
    fireEvent.click(screen.getByRole("menuitemradio", { name: "Acción" }));
    expect(onGenre).toHaveBeenCalledWith("Acción");
    expect(apiMock.getGenres).toHaveBeenCalledWith("movie");
  });

  it("sin géneros ni varias bibliotecas no enseña nada", async () => {
    apiMock.getGenres.mockResolvedValue([]);
    apiMock.getLibraries.mockResolvedValue([
      { id: "l1", name: "Pelis", content_type: "movies" },
    ]);
    const { container } = render(
      <QueryClientProvider client={new QueryClient()}>
        <BrowsePickers
          type="movie"
          genre=""
          onGenre={() => {}}
          onLibrary={() => {}}
        />
      </QueryClientProvider>,
    );
    await new Promise((r) => setTimeout(r, 20));
    expect(container).toBeEmptyDOMElement();
  });
});
