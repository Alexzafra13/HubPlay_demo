import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import "@/i18n";
import { OnlineListSection, OnlineRailSection } from "./OnlineRails";
import { api } from "@/api/client";
import { useOnlineHome } from "@/api/hooks";
import { mergeHomeSections } from "@/components/home/homeSections";

vi.mock("@/api/client", () => ({
  api: { getOnlineHome: vi.fn(), getOnlineList: vi.fn(), getMyPreferences: vi.fn().mockResolvedValue({}) },
}));

// Las filas online como las pone Inicio (sin nada guardado: en su orden).
function OnlineRails() {
  const { data } = useOnlineHome();
  return mergeHomeSections([], data).map((s) =>
    s.type === "online_rail" ? (
      <OnlineRailSection key={s.id} id={s.key ?? ""} />
    ) : (
      <OnlineListSection key={s.id} listKey={s.key ?? ""} />
    ),
  );
}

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
      lists: [],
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
    vi.mocked(api.getOnlineHome).mockResolvedValue({ rails: [], lists: [] });
    render(wrap(<OnlineRails />));
    await vi.waitFor(() => expect(screen.queryByRole("heading")).toBeNull());
    expect(screen.queryByTestId("online-card")).toBeNull();
  });
});

describe("OnlineRails: listas de los add-ons", () => {
  it("pide cada lista al acercarse, la titula con su tipo y quita la que queda vacía", async () => {
    // Las filas se piden al verse: aquí todo está a la vista.
    const observers: (() => void)[] = [];
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        cb: IntersectionObserverCallback;
        constructor(cb: IntersectionObserverCallback) {
          this.cb = cb;
        }
        observe() {
          observers.push(() => this.cb([{ isIntersecting: true } as IntersectionObserverEntry], this as never));
        }
        disconnect() {}
      },
    );
    vi.mocked(api.getOnlineHome).mockResolvedValue({
      rails: [],
      lists: [
        { addon: "a1", addon_name: "Listas", type: "movie", id: "nfx", name: "Netflix", genres: [], paged: true },
        { addon: "a1", addon_name: "Listas", type: "series", id: "vacia", name: "Vacía", genres: [], paged: false },
      ],
    });
    vi.mocked(api.getOnlineList).mockImplementation(async (l) =>
      l.id === "nfx"
        ? { items: [{ id: "tt7", type: "movie", title: "Roma", source: "online" }], next: 100 }
        : { items: [], next: null },
    );
    render(wrap(<OnlineRails />));

    await screen.findByRole("heading", { name: /Netflix · (Películas|Movies)/ });
    expect(api.getOnlineList).not.toHaveBeenCalled();
    observers.forEach((fire) => fire());

    expect(await screen.findByTestId("online-card")).toHaveAttribute("href", "/online/movie/tt7");
    expect(api.getOnlineList).toHaveBeenCalledWith(
      { addon: "a1", addon_name: "Listas", type: "movie", id: "nfx", name: "Netflix", genres: [], paged: true },
      { limit: 20, lang: expect.any(String), region: "" },
    );
    expect(screen.getAllByRole("link", { name: /Ver todo|See all/i })[0]).toHaveAttribute(
      "href",
      "/online/list/a1/movie/nfx",
    );
    await vi.waitFor(() => expect(screen.queryByRole("heading", { name: /Vacía/ })).toBeNull());
    vi.unstubAllGlobals();
  });
});

describe("OnlineRails: filas de TMDb", () => {
  it("se titulan con su nombre (mezclan películas y series) y abren la ficha por su id de TMDb", async () => {
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        cb: IntersectionObserverCallback;
        constructor(cb: IntersectionObserverCallback) {
          this.cb = cb;
        }
        observe() {
          this.cb([{ isIntersecting: true } as IntersectionObserverEntry], this as never);
        }
        disconnect() {}
      },
    );
    vi.mocked(api.getOnlineHome).mockResolvedValue({
      rails: [],
      lists: [{ addon: "tmdb", addon_name: "TMDb", type: "all", id: "provider:8", name: "Popular en Netflix", genres: [], paged: true }],
    });
    vi.mocked(api.getOnlineList).mockResolvedValue({
      items: [{ id: "tmdb:66732", type: "series", title: "Stranger Things", source: "online" }],
      next: 20,
    });
    render(wrap(<OnlineRails />));
    expect(await screen.findByRole("heading", { name: "Popular en Netflix" })).toBeInTheDocument();
    expect(await screen.findByTestId("online-card")).toHaveAttribute("href", "/online/series/tmdb%3A66732");
    vi.unstubAllGlobals();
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
