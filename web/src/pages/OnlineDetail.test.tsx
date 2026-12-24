import type { OnlineStreams, StreamCandidate } from "@/api/types";
import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import i18n from "@/i18n";
import OnlineDetail from "./OnlineDetail";
import { api } from "@/api/client";
import { useAuthStore } from "@/store/auth";

/** La respuesta de /addons/streams con estas fuentes. */
const streamList = (candidates: StreamCandidate[], extra: Partial<OnlineStreams> = {}): OnlineStreams => ({
  candidates,
  limited: [],
  found: candidates.length,
  dropped: {},
  failed: [],
  ...extra,
});

vi.mock("@/api/client", () => ({
  api: {
    getOnlineMeta: vi.fn(),
    getOnlineStreams: vi.fn(),
    getMyPreferences: vi.fn().mockResolvedValue({}),
    getOnlineProgress: vi.fn().mockResolvedValue(null),
  },
}));

vi.mock("@/components/online/OnlinePlayer", () => ({
  OnlinePlayer: (p: { id: string; startAt?: number; preferBinge?: string }) => (
    <div data-testid="player">
      {p.id}|{p.startAt ?? 0}|{p.preferBinge ?? ""}
    </div>
  ),
}));

function renderDetail(url = "/online/movie/tt1") {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <Routes>
          <Route path="/online/:type/:id" element={<OnlineDetail />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(async () => {
  await i18n.changeLanguage("en");
});

describe("Ficha online: idioma del audio", () => {
  it("no ofrece castellano si ninguna fuente lo tiene; elige inglés", async () => {
    await i18n.changeLanguage("es");
    vi.mocked(api.getOnlineMeta).mockResolvedValue({
      title: { id: "tt1", type: "movie", title: "Avatar", source: "online" },
      episodes: [],
    } as never);
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([{ key: "a", addon: "A", label: "Hindi-English", web_ready: true, langs: ["hin", "eng"] }]));
    renderDetail();
    expect(await screen.findByRole("button", { name: /Idioma del audio|Audio language/ })).toHaveTextContent(/Inglés|English/);
    expect(screen.queryByText(/^Español$/)).not.toBeInTheDocument();
  });

});

describe("Ficha online: descargar", () => {
  it("no se ofrece en lo de una cuenta Xtream", async () => {
    useAuthStore.setState({ user: { id: "u", role: "admin" } as never });
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([]));
    for (const [id, buttons] of [["tt1", 1], ["xt.l1.1", 0]] as const) {
      vi.mocked(api.getOnlineMeta).mockResolvedValue({
        title: { id, type: "movie", title: "Dune", source: "online" },
        episodes: [],
      } as never);
      const { unmount } = renderDetail(`/online/movie/${id}`);
      await screen.findByRole("heading", { name: "Dune" });
      expect(screen.queryAllByRole("button", { name: /Download to|Descargar a/ })).toHaveLength(buttons);
      unmount();
    }
    useAuthStore.setState({ user: null });
  });
});

describe("Ficha online: reparto y relacionadas", () => {
  it("enseña el reparto con foto y las relacionadas, como la ficha local", async () => {
    vi.mocked(api.getOnlineMeta).mockResolvedValue({
      title: { id: "tt1", type: "movie", title: "Origen", source: "online" },
      people: [{ name: "Leonardo DiCaprio", character: "Cobb", photo_url: "/api/v1/addons/image/l" }],
      related: [{ id: "tmdb:157336", type: "movie", title: "Interstellar", source: "online", year: 2014 }],
      episodes: [],
    } as never);
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([]));
    renderDetail();
    expect(await screen.findByText("Leonardo DiCaprio")).toBeInTheDocument();
    expect(screen.getByText("Cobb")).toBeInTheDocument();
    const card = screen.getByTestId("online-card");
    expect(card).toHaveAttribute("href", "/online/movie/tmdb%3A157336");
  });
});

describe("Ficha online: seguir viendo", () => {
  it("película empezada: Reanudar desde donde iba, o desde el principio", async () => {
    vi.mocked(api.getOnlineMeta).mockResolvedValue({
      title: { id: "tt1", type: "movie", title: "Origen", source: "online" },
      episodes: [],
    } as never);
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([{ key: "a", addon: "A", label: "x", web_ready: true }]));
    vi.mocked(api.getOnlineProgress).mockResolvedValue({ type: "movie", title_id: "tt1", title: "Origen", position: 3750, duration: 8000 });
    renderDetail();
    expect(await screen.findByRole("button", { name: /Reanudar · 1:02:30|Resume/ })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Desde el principio|From the start/ })).toBeInTheDocument();
  });

  it("serie: Continuar con el episodio que toca y su release; desde Seguir viendo arranca solo", async () => {
    vi.mocked(api.getOnlineMeta).mockResolvedValue({
      title: { id: "tt9", type: "series", title: "Serie", source: "online" },
      episodes: [
        { id: "tt9:1:1", season: 1, episode: 1, title: "Uno" },
        { id: "tt9:1:2", season: 1, episode: 2, title: "Dos" },
      ],
    } as never);
    vi.mocked(api.getOnlineProgress).mockResolvedValue({
      type: "series", title_id: "tt9", episode_id: "tt9:1:2", title: "Serie", position: 0, duration: 0, binge_group: "rel",
    });
    renderDetail("/online/series/tt9?play=1");
    expect(await screen.findByTestId("player")).toHaveTextContent("tt9:1:2|0|rel");
    expect(screen.getByRole("button", { name: /Continuar · T1 · E2|Continue/ })).toBeInTheDocument();
  });
});

describe("Ficha online: aviso de idioma", () => {
  it("serie sin audio en los idiomas elegidos: lo avisa con las fuentes del episodio que toca", async () => {
    vi.mocked(api.getOnlineMeta).mockResolvedValue({
      title: { id: "tt36475261", type: "series", title: "Orgullo y prejuicio", source: "online" },
      episodes: [{ id: "tt36475261:1:1", season: 1, episode: 1, title: "Uno" }],
    } as never);
    vi.mocked(api.getOnlineProgress).mockResolvedValue(null);
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([], { found: 43, dropped: { language: 42 } }));
    renderDetail("/online/series/tt36475261");
    expect(await screen.findByText(/42 fuentes en otros idiomas|42 sources in other languages/)).toBeInTheDocument();
    expect(api.getOnlineStreams).toHaveBeenCalledWith("series", "tt36475261:1:1", false);
  });
});
