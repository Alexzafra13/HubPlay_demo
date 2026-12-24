import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import "@/i18n";
import { HomeLayoutSettings } from "./HomeLayoutSettings";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({
  api: {
    getHomeLayout: vi.fn(),
    getOnlineHome: vi.fn(),
    getLibraries: vi.fn(),
    listAllPeerLibraries: vi.fn(),
    getMyPreferences: vi.fn(),
    setMyPreference: vi.fn(),
  },
}));

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={qc}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>
  );
}

const KEY = "home.rows";
const saved = () => JSON.parse(vi.mocked(api.setMyPreference).mock.calls.at(-1)![1]) as { id: string; visible: boolean }[];

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.getMyPreferences).mockResolvedValue({});
  vi.mocked(api.setMyPreference).mockResolvedValue(undefined as never);
  vi.mocked(api.getLibraries).mockResolvedValue([]);
  vi.mocked(api.listAllPeerLibraries).mockResolvedValue([]);
  // Lo que tenía en la lista larga de antes: las recomendaciones, apagadas.
  vi.mocked(api.getHomeLayout).mockResolvedValue({
    version: 1,
    sections: [
      { id: "recommended", type: "recommended", visible: false },
      { id: "live_now", type: "live_now", visible: false, unavailable: true },
    ],
  });
  vi.mocked(api.getOnlineHome).mockResolvedValue({
    region: "ES",
    rails: [],
    lists: [
      { addon: "tmdb", addon_name: "TMDb", type: "all", id: "provider:8", name: "Popular en Netflix", platform: "Netflix", genres: [], paged: true },
      { addon: "a1", addon_name: "Trakt", type: "movie", id: "w", name: "Pendientes", genres: [], paged: true },
    ],
  });
});

describe("Personalizar inicio", () => {
  it("son ocho filas y las listas de add-ons, apagadas; lo que no puede tener nada no se enciende", async () => {
    render(wrap(<HomeLayoutSettings />));
    const list = await screen.findByRole("switch", { name: /Pendientes/ });
    expect(screen.getAllByRole("switch")).toHaveLength(9);
    expect(list).toHaveAttribute("aria-checked", "false");
    expect(screen.getByRole("switch", { name: "Streaming services" })).toHaveAttribute("aria-checked", "true");
    // Lo apagado antes sigue apagado, y se puede encender.
    const recommended = screen.getByRole("switch", { name: /Recommended/ });
    expect(recommended).toHaveAttribute("aria-checked", "false");
    expect(recommended).toBeEnabled();
    // Sin canales, sin amigos y sin cartelera.
    for (const name of [/Live now/i, /friends/i, "Movies in theaters"]) {
      expect(screen.getByRole("switch", { name })).toBeDisabled();
    }
  });

  it("apagar y mover se guarda entero, y ya no se mira la lista de antes", async () => {
    const user = userEvent.setup();
    render(wrap(<HomeLayoutSettings />));
    await screen.findByRole("switch", { name: /Pendientes/ });
    await user.click(screen.getByRole("switch", { name: "Recently added" }));
    expect(vi.mocked(api.setMyPreference).mock.calls[0][0]).toBe(KEY);
    expect(saved().find((r) => r.id === "recent")?.visible).toBe(false);
    expect(saved().find((r) => r.id === "recommended")?.visible).toBe(false);

    await user.click(screen.getByRole("button", { name: /Move down: Continue watching/i }));
    expect(saved().map((r) => r.id).slice(0, 2)).toEqual(["live", "continue"]);
  });

  it("con las filas ya guardadas no pide la lista de antes", async () => {
    vi.mocked(api.getMyPreferences).mockResolvedValue({ [KEY]: JSON.stringify([{ id: "cinema", visible: true }]) });
    render(wrap(<HomeLayoutSettings />));
    const switches = await screen.findAllByRole("switch");
    expect(switches[0]).toHaveAccessibleName("Movies in theaters");
    expect(api.getHomeLayout).not.toHaveBeenCalled();
  });

  it("deja elegir el país de las plataformas", async () => {
    render(wrap(<HomeLayoutSettings />));
    // Muchos países: select nativo.
    const select = await screen.findByRole("combobox", { name: /País de las plataformas|Platforms country/ });
    expect(within(select).getByRole("option", { name: /Automático|Automatic/ })).toBeInTheDocument();
    expect(within(select).getByRole("option", { name: /México|Mexico/ })).toBeInTheDocument();
  });
});
