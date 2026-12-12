import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, fireEvent } from "@testing-library/react";
import { MemoryRouter, Routes, Route, useLocation } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import "@/i18n";

// Hoisted mock so the api module is replaced before MediaBrowse imports it.
const apiMock = vi.hoisted(() => ({
  getItems: vi.fn(),
  getCollections: vi.fn(),
}));

vi.mock("@/api/client", () => ({
  api: apiMock,
}));

// Stub MediaGrid so we can assert on the items prop without relying on
// the real grid's image loading + intersection-observer pipeline.
vi.mock("@/components/media", async () => {
  const actual =
    await vi.importActual<typeof import("@/components/media")>("@/components/media");
  return {
    ...actual,
    MediaGrid: ({ items }: { items: { id: string; title: string }[] }) => (
      <ul data-testid="media-grid">
        {items.map((item) => (
          <li key={item.id} data-testid="media-item">
            {item.title}
          </li>
        ))}
      </ul>
    ),
  };
});

import MediaBrowse from "./MediaBrowse";
import { SearchBar } from "@/components/layout/SearchBar";

function LocationProbe() {
  const { search } = useLocation();
  return <output data-testid="location">{search}</output>;
}

function makeWrapper(initialURL: string) {
  return function Wrapper({ children }: { children: React.ReactNode }) {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    return (
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[initialURL]}>
          <Routes>
            <Route path="/movies" element={children} />
          </Routes>
          <LocationProbe />
        </MemoryRouter>
      </QueryClientProvider>
    );
  };
}

beforeEach(() => {
  apiMock.getItems.mockReset();
  apiMock.getCollections.mockReset();
  apiMock.getItems.mockResolvedValue({ items: [], total: 0 });
  apiMock.getCollections.mockResolvedValue({ collections: [] });
});

describe("MediaBrowse — búsqueda en la sección", () => {
  it("manda la búsqueda y la biblioteca de la URL a /items, por título", async () => {
    apiMock.getItems.mockResolvedValueOnce({
      items: [
        {
          id: "m1",
          type: "movie",
          title: "The Result",
          original_title: null,
          year: 2015,
          sort_title: "result",
        },
      ],
      total: 1,
    });

    const Wrapper = makeWrapper(
      "/movies?q=batman&library_id=lib1",
    );
    render(
      <Wrapper>
        <MediaBrowse type="movie" />
      </Wrapper>,
    );

    await waitFor(() => {
      expect(apiMock.getItems).toHaveBeenCalled();
    });
    const call = apiMock.getItems.mock.calls[0][0];
    expect(call).toMatchObject({
      type: "movie",
      q: "batman",
      library_id: "lib1",
    });
    // Default sort still maps to the alphabetical wire pair.
    expect(call.sort_by).toBe("sort_title");
    expect(call.sort_order).toBe("asc");

    expect(await screen.findByText("The Result")).toBeInTheDocument();
  });

  it("does not filter the grid client-side: every item the API returns is shown", async () => {
    apiMock.getItems.mockResolvedValueOnce({
      items: [
        {
          id: "a",
          type: "movie",
          title: "Match",
          original_title: null,
          year: 1999,
          sort_title: "match",
        },
        {
          id: "b",
          type: "movie",
          // Title that wouldn't match the URL `?q=` if filtering were
          // happening locally — proves the page trusts the server's
          // result set rather than re-running a substring filter.
          title: "Completely Different Title",
          original_title: null,
          year: 1999,
          sort_title: "completely different title",
        },
      ],
      total: 2,
    });

    const Wrapper = makeWrapper("/movies?q=match");
    render(
      <Wrapper>
        <MediaBrowse type="movie" />
      </Wrapper>,
    );

    const items = await screen.findAllByTestId("media-item");
    expect(items).toHaveLength(2);
  });

  it("la lupa de la barra de arriba busca en la sección, aquí mismo", async () => {
    const Wrapper = makeWrapper("/movies");
    render(
      <Wrapper>
        <SearchBar />
        <MediaBrowse type="movie" />
      </Wrapper>,
    );

    fireEvent.click(screen.getByRole("button", { name: /^(buscar|search)$/i }));
    expect(screen.getByRole("textbox")).toHaveAttribute("placeholder", expect.stringMatching(/películas|movies/i));
    // Tecla a tecla: con la caja atada a la URL se perdían letras.
    await userEvent.type(screen.getByRole("textbox"), "dune");

    expect(screen.getByRole("textbox")).toHaveValue("dune");
    expect(screen.getByTestId("location")).toHaveTextContent("q=dune");
    await waitFor(() => {
      const calls = apiMock.getItems.mock.calls.map((c) => c[0]);
      expect(calls.some((p) => p.q === "dune")).toBe(true);
    });

    // Borrar el texto quita la búsqueda.
    fireEvent.click(screen.getByRole("button", { name: /^(cancelar|cancel)$/i }));
    expect(screen.getByTestId("location")).not.toHaveTextContent("q=");
  });
});

describe("MediaBrowse — vista Colecciones", () => {
  it("el selector cambia a Colecciones y la búsqueda filtra por nombre sin tildes", async () => {
    apiMock.getCollections.mockResolvedValue({
      collections: [
        { id: "c1", name: "Los Vengadores - Colección", item_count: 4 },
        { id: "c2", name: "Kingsman - Colección", item_count: 3 },
      ],
    });
    const Wrapper = makeWrapper("/movies");
    render(
      <Wrapper>
        <SearchBar />
        <MediaBrowse type="movie" />
      </Wrapper>,
    );

    fireEvent.click(screen.getByRole("radio", { name: /colecciones|collections/i }));
    expect(screen.getByTestId("location")).toHaveTextContent("view=collections");
    expect(await screen.findByText("Kingsman - Colección")).toBeInTheDocument();
    expect(screen.queryByTestId("media-grid")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: /^(buscar|search)$/i }));
    expect(screen.getByRole("textbox")).toHaveAttribute("placeholder", expect.stringMatching(/colecciones|collections/i));
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "vengadores - coleccion" } });
    await waitFor(() => expect(screen.queryByText("Kingsman - Colección")).toBeNull());
    expect(screen.getByText("Los Vengadores - Colección")).toBeInTheDocument();
  });

  it("Series no tiene selector de vista", () => {
    const Wrapper = makeWrapper("/movies");
    render(
      <Wrapper>
        <MediaBrowse type="series" />
      </Wrapper>,
    );
    expect(screen.queryByRole("radiogroup")).toBeNull();
  });
});
