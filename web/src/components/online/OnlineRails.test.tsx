import { beforeEach, describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import "@/i18n";
import { AddonListRow, CinemaRow, PlatformsRow, TrendingRow } from "./OnlineRails";
import { api } from "@/api/client";
import type { OnlineList } from "@/api/types";

vi.mock("@/api/client", () => ({
  api: { getOnlineHome: vi.fn(), getOnlineList: vi.fn(), getMyPreferences: vi.fn(), setMyPreference: vi.fn() },
}));

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={qc}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>
  );
}

const tmdb = (id: string, name: string, platform?: string): OnlineList => ({
  addon: "tmdb", addon_name: "TMDb", type: platform ? "all" : "movie", id, name, platform, genres: [], paged: true,
});

// Las filas piden lo suyo al verse: `show` las trae a la pantalla.
let observers: (() => void)[] = [];
const show = () => observers.forEach((fire) => fire());

beforeEach(() => {
  vi.clearAllMocks();
  observers = [];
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
  const prefs: Record<string, string> = {};
  vi.mocked(api.getMyPreferences).mockImplementation(async () => ({ ...prefs }));
  vi.mocked(api.setMyPreference).mockImplementation(async (key, value) => void (prefs[key] = value));
  vi.mocked(api.getOnlineList).mockImplementation(async (l) => ({
    items: l.id.endsWith("vacia") ? [] : [{ id: `tmdb:${l.id}`, type: "series", title: `De ${l.id}`, source: "online" }],
    next: null,
  }));
});

describe("Tendencias", () => {
  it("sin TMDb sale la primera de los catálogos, y lo local abre su ficha", async () => {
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
    render(wrap(<TrendingRow />));
    const cards = await screen.findAllByTestId("online-card");
    expect(cards).toHaveLength(2);
    expect(cards[0]).toHaveAttribute("href", "/movies/item-9");
    expect(within(cards[0]).getByTitle(/En tu biblioteca|In your library/)).toBeInTheDocument();
    expect(cards[1]).toHaveAttribute("href", "/online/series/tt2");
  });

  it("con TMDb, su lista de la semana", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValue({
      rails: [{ id: "trending", items: [{ id: "tt1", type: "movie", title: "A", source: "online" }] }],
      lists: [tmdb("trending", "Tendencias de la semana")],
    });
    render(wrap(<TrendingRow />));
    await screen.findByRole("heading", { name: "Trending" });
    show();
    expect(await screen.findByTestId("online-card")).toHaveAttribute("href", "/online/series/tmdb%3Atrending");
  });

  it("sin nada no pinta nada", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValue({ rails: [], lists: [] });
    render(wrap(<><TrendingRow /><CinemaRow /><PlatformsRow /></>));
    await vi.waitFor(() => expect(api.getOnlineHome).toHaveBeenCalled());
    expect(screen.queryByRole("heading")).toBeNull();
  });
});

describe("Plataformas", () => {
  const lists = [tmdb("provider:8", "Popular en Netflix", "Netflix"), tmdb("provider:vacia", "Popular en Rara", "Rara")];

  it("una sola fila: pide solo la elegida, al verse, y recuerda la elección", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValue({ rails: [], lists });
    render(wrap(<PlatformsRow />));
    expect(await screen.findByRole("tab", { name: "Netflix" })).toHaveAttribute("aria-selected", "true");
    expect(api.getOnlineList).not.toHaveBeenCalled();
    show();
    expect(await screen.findByTestId("online-card")).toBeInTheDocument();
    expect(api.getOnlineList).toHaveBeenCalledTimes(1);

    // Una sin nada lo dice, sin quitar los botones para volver.
    fireEvent.click(screen.getByRole("tab", { name: "Rara" }));
    expect(await screen.findByText("Nothing here right now.")).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Netflix" })).toBeInTheDocument();
    expect(api.setMyPreference).toHaveBeenCalledWith("home.platform", JSON.stringify("provider:vacia"));
  });

  it("si la recordada ya no está (otro país), la primera", async () => {
    vi.mocked(api.getMyPreferences).mockResolvedValue({ "home.platform": JSON.stringify("provider:99") });
    vi.mocked(api.getOnlineHome).mockResolvedValue({ rails: [], lists });
    render(wrap(<PlatformsRow />));
    expect(await screen.findByRole("tab", { name: "Netflix" })).toHaveAttribute("aria-selected", "true");
  });
});

describe("Listas de los add-ons", () => {
  const list: OnlineList = { addon: "a1", addon_name: "Trakt", type: "movie", id: "nfx", name: "Mi lista", genres: [], paged: true };

  it("se titula con su tipo y enlaza a la lista entera; vacía, no sale", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValue({ rails: [], lists: [list, { ...list, id: "vacia", name: "Vacía" }] });
    render(wrap(<><AddonListRow id="a1/movie/nfx" /><AddonListRow id="a1/movie/vacia" /></>));
    await screen.findByRole("heading", { name: /Mi lista · (Películas|Movies)/ });
    expect(screen.getAllByRole("link", { name: /Ver todo|See all/i })[0]).toHaveAttribute("href", "/online/list/a1/movie/nfx");
    show();
    await screen.findByTestId("online-card");
    await vi.waitFor(() => expect(screen.queryByRole("heading", { name: /Vacía/ })).toBeNull());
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
