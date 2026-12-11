import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";

const apiMock = vi.hoisted(() => ({
  getGenres: vi.fn(),
  getCollections: vi.fn(),
  getLatestItems: vi.fn(),
  getLibraries: vi.fn(),
}));
vi.mock("@/api/client", () => ({ api: apiMock }));
vi.mock("@/api/hooks/federation", () => ({
  useAllPeerLibraries: () => ({ data: [] }),
}));

import { MegaMenuBody } from "./MainNavExtras";
import { MAIN_NAV } from "./navConfig";

function renderMovies() {
  const movies = MAIN_NAV.find((i) => i.id === "movies");
  if (movies?.kind !== "menu") throw new Error("sin menú de películas");
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <MegaMenuBody
          sectionId="movies"
          groups={movies.groups}
          onItemClick={() => {}}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("MegaMenuBody", () => {
  // Los géneros llegan en el idioma de los metadatos; una lista fija en
  // inglés ("?genre=Action") no filtraba nada.
  it("enlaza los géneros del catálogo, los más usados primero", async () => {
    apiMock.getGenres.mockResolvedValue([
      { name: "Drama", count: 2 },
      { name: "Acción", count: 9 },
    ]);
    apiMock.getCollections.mockResolvedValue({ collections: [] });
    apiMock.getLatestItems.mockResolvedValue([]);
    apiMock.getLibraries.mockResolvedValue([]);
    renderMovies();

    const accion = await screen.findByRole("menuitem", { name: /Acción/ });
    expect(accion).toHaveAttribute("href", "/movies?genre=Acci%C3%B3n");
    const pills = screen
      .getAllByRole("menuitem")
      .filter((a) => a.getAttribute("href")?.includes("genre="));
    expect(pills.map((a) => a.textContent)).toEqual(["Acción9", "Drama2"]);
    expect(apiMock.getGenres).toHaveBeenCalledWith("movie");
  });

  it("enseña las colecciones como pósters", async () => {
    apiMock.getGenres.mockResolvedValue([]);
    apiMock.getCollections.mockResolvedValue({
      collections: [
        { id: "c1", name: "Saga", poster_url: "/p.jpg", item_count: 3 },
      ],
    });
    apiMock.getLatestItems.mockResolvedValue([]);
    apiMock.getLibraries.mockResolvedValue([]);
    renderMovies();

    expect(
      await screen.findByRole("menuitem", { name: "Saga" }),
    ).toHaveAttribute("href", "/collections/c1");
  });
});
