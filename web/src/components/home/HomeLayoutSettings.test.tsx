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
    putHomeLayout: vi.fn(),
    getOnlineHome: vi.fn(),
    getOnlineList: vi.fn(),
    getMyPreferences: vi.fn().mockResolvedValue({}),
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

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.getMyPreferences).mockResolvedValue({});
  vi.mocked(api.getHomeLayout).mockResolvedValue({
    version: 1,
    sections: [
      { id: "continue_watching", type: "continue_watching", visible: true },
      { id: "live_now", type: "live_now", visible: true, unavailable: true },
      { id: "because_you_watched", type: "because_you_watched", visible: true },
    ],
  });
  vi.mocked(api.getOnlineHome).mockResolvedValue({
    region: "ES",
    rails: [],
    lists: [
      { addon: "tmdb", addon_name: "TMDb", type: "all", id: "provider:8", name: "Popular en Netflix", genres: [], paged: true },
      { addon: "tmdb", addon_name: "TMDb", type: "all", id: "provider:999", name: "Popular en Vacía", genres: [], paged: true, default_hidden: true },
    ],
  });
  vi.mocked(api.getOnlineList).mockImplementation(async (l) =>
    l.id === "provider:8"
      ? { items: [{ id: "tmdb:1", type: "movie", title: "A", source: "online" }], next: null }
      : { items: [], next: null },
  );
});

describe("Personalizar inicio", () => {
  it("enseña todas las filas, también las online, y las que no tienen nada no se pueden encender", async () => {
    render(wrap(<HomeLayoutSettings />));
    const netflix = await screen.findByRole("switch", { name: "Popular en Netflix" });
    expect(netflix).toBeEnabled();
    expect(netflix).toHaveAttribute("aria-checked", "true");

    // La plataforma vacía y la TV en directo sin canales: "Sin contenido".
    const empty = await screen.findByRole("switch", { name: "Popular en Vacía" });
    await vi.waitFor(() => expect(empty).toBeDisabled());
    expect(screen.getByRole("switch", { name: /En directo|Live now/ })).toBeDisabled();
    expect(screen.getAllByText(/Sin contenido|No content/).length).toBeGreaterThanOrEqual(2);
  });

  it("encender o apagar una fila online la guarda con su clave", async () => {
    vi.mocked(api.putHomeLayout).mockImplementation(async (l) => l);
    const user = userEvent.setup();
    render(wrap(<HomeLayoutSettings />));
    await user.click(await screen.findByRole("switch", { name: "Popular en Netflix" }));
    const saved = vi.mocked(api.putHomeLayout).mock.calls[0][0];
    const row = saved.sections.find((s) => s.key === "tmdb/all/provider:8");
    expect(row).toMatchObject({ type: "online_list", visible: false });
    // Las online van donde iba el bloque: antes de "Porque viste".
    expect(saved.sections.map((s) => s.id).indexOf("online:tmdb/all/provider:8")).toBeLessThan(
      saved.sections.map((s) => s.id).indexOf("because_you_watched"),
    );
  });

  it("deja elegir el país de las plataformas", async () => {
    render(wrap(<HomeLayoutSettings />));
    // Muchos países: select nativo.
    const select = await screen.findByRole("combobox", { name: /País de las plataformas|Platforms country/ });
    expect(within(select).getByRole("option", { name: /Automático|Automatic/ })).toBeInTheDocument();
    expect(within(select).getByRole("option", { name: /México|Mexico/ })).toBeInTheDocument();
  });
});
