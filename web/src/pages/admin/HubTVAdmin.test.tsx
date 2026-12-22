// Admin → HubPlay TV: crear un canal con el asistente (plantilla →
// contenido → ajustes), ver la semana de muestra antes de guardar y
// apagar uno desde la lista.

import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import i18n from "@/i18n";

const apiMock = vi.hoisted(() => ({
  getHubTVAdminChannels: vi.fn(),
  createHubTVChannel: vi.fn(),
  updateHubTVChannel: vi.fn(),
  deleteHubTVChannel: vi.fn(),
  previewHubTVChannel: vi.fn(),
  getLibraries: vi.fn().mockResolvedValue([]),
  getGenres: vi.fn().mockResolvedValue([{ name: "Acción", count: 3 }]),
  getCollections: vi.fn().mockResolvedValue({ collections: [] }),
  getItems: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  searchItems: vi.fn().mockResolvedValue([]),
  getItem: vi.fn(),
}));
vi.mock("@/api/client", () => ({ api: apiMock }));

import HubTVAdmin from "./HubTVAdmin";

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <HubTVAdmin />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  await i18n.changeLanguage("es");
  for (const f of Object.values(apiMock)) f.mockClear();
});

describe("HubTVAdmin", () => {
  it("crea un canal de series con la semana de muestra antes de guardar", async () => {
    apiMock.getHubTVAdminChannels.mockResolvedValue([]);
    apiMock.previewHubTVChannel.mockResolvedValue([
      { date: "2027-03-10", slots: [
        { start: "2027-03-10T08:50:00Z", end: "2027-03-10T09:00:00Z", kind: "filler" },
        { start: "2027-03-10T09:00:00Z", end: "2027-03-10T09:30:00Z", kind: "episode", title: "Friends", subtitle: "T1 · E1 · Piloto" },
      ] },
    ]);
    apiMock.createHubTVChannel.mockImplementation(async (c) => ({ ...c, id: "new" }));
    renderPage();

    fireEvent.click(await screen.findByRole("button", { name: "Nuevo canal" }));
    fireEvent.click(screen.getByRole("button", { name: /^Series/ }));
    fireEvent.click(screen.getByRole("button", { name: "Siguiente" }));
    expect(screen.getByRole("button", { name: "Toda la biblioteca" })).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(screen.getByRole("button", { name: "Siguiente" }));
    expect(screen.getByDisplayValue("HubPlay Series")).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Ver la semana" }));
    expect(await screen.findByText("Continuidad")).toBeInTheDocument();
    expect(screen.getByText("Friends")).toBeInTheDocument();
    expect(apiMock.createHubTVChannel).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    await waitFor(() => expect(apiMock.createHubTVChannel).toHaveBeenCalled());
    expect(apiMock.createHubTVChannel.mock.calls[0][0]).toMatchObject({
      name: "HubPlay Series", template: "series", number: 1, enabled: true, content: {},
      options: { advance_episodes: true },
    });
  });

  it("elegir contenido: sugerencias, un buscador para todo y lo elegido arriba", async () => {
    apiMock.getHubTVAdminChannels.mockResolvedValue([]);
    apiMock.createHubTVChannel.mockImplementation(async (c) => c);
    apiMock.getCollections.mockResolvedValue({
      collections: Array.from({ length: 30 }, (_, i) => ({ id: `col${i}`, name: `Saga ${i} - Colección`, item_count: i === 25 ? 1 : 3 })),
    });
    apiMock.searchItems.mockResolvedValue([{ id: "s1", type: "series", title: "Friends", year: 1994 }]);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Nuevo canal" }));
    fireEvent.click(screen.getByRole("button", { name: "Siguiente" }));
    fireEvent.click(screen.getByRole("button", { name: "Elegir" }));
    // Sin escribir: pocas sugerencias, no las 30 sagas.
    fireEvent.click(await screen.findByRole("checkbox", { name: "Acción" }));
    expect(await screen.findByRole("checkbox", { name: "Saga 0" })).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: "Saga 25" })).toBeNull();
    // Un buscador para géneros, sagas y series.
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "25" } });
    fireEvent.click(await screen.findByRole("checkbox", { name: "Saga 25" }));
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "frie" } });
    fireEvent.click(await screen.findByRole("checkbox", { name: "Friends" }));
    // Lo elegido arriba, y se quita desde ahí.
    expect(screen.getByRole("button", { name: "Quitar Saga 25" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Quitar Acción" }));
    fireEvent.click(screen.getByRole("button", { name: "Siguiente" }));
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    await waitFor(() => expect(apiMock.createHubTVChannel).toHaveBeenCalled());
    expect(apiMock.createHubTVChannel.mock.calls[0][0].content).toEqual({ genres: [], collection_ids: ["col25"], series_ids: ["s1"] });
    apiMock.getCollections.mockResolvedValue({ collections: [] });
  });

  it("apagar un canal desde la lista", async () => {
    const ch = { id: "c1", name: "HubPlay Cine", number: 1, color: "#e50914", template: "cinema", content: {}, enabled: true,
      options: { advance_episodes: false, no_repeat_days: 14, on_the_hour: true, trailers: true } };
    apiMock.getHubTVAdminChannels.mockResolvedValue([ch]);
    apiMock.updateHubTVChannel.mockImplementation(async (_id, c) => c);
    renderPage();
    expect(await screen.findByText("HubPlay Cine")).toBeInTheDocument();
    expect(screen.getByText(/Cine · Toda la biblioteca/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("switch", { name: "Encendido" }));
    await waitFor(() => expect(apiMock.updateHubTVChannel).toHaveBeenCalledWith("c1", expect.objectContaining({ enabled: false })));
  });
});
