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
  searchItems: vi.fn().mockResolvedValue([]),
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

  it("elegir contenido: un género", async () => {
    apiMock.getHubTVAdminChannels.mockResolvedValue([]);
    apiMock.createHubTVChannel.mockImplementation(async (c) => c);
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Nuevo canal" }));
    fireEvent.click(screen.getByRole("button", { name: "Siguiente" }));
    fireEvent.click(screen.getByRole("button", { name: "Elegir" }));
    fireEvent.click(await screen.findByRole("button", { name: "Acción" }));
    fireEvent.click(screen.getByRole("button", { name: "Siguiente" }));
    fireEvent.click(screen.getByRole("button", { name: "Guardar" }));
    await waitFor(() => expect(apiMock.createHubTVChannel).toHaveBeenCalled());
    expect(apiMock.createHubTVChannel.mock.calls[0][0].content).toEqual({ genres: ["Acción"] });
  });

  it("muchas sagas: se ven unas pocas, con buscador y 'Ver más'", async () => {
    apiMock.getHubTVAdminChannels.mockResolvedValue([]);
    apiMock.getCollections.mockResolvedValue({
      collections: Array.from({ length: 30 }, (_, i) => ({ id: `col${i}`, name: `Saga ${i} - Colección`, item_count: 2 })),
    });
    renderPage();
    fireEvent.click(await screen.findByRole("button", { name: "Nuevo canal" }));
    fireEvent.click(screen.getByRole("button", { name: "Siguiente" }));
    fireEvent.click(screen.getByRole("button", { name: "Elegir" }));
    expect(await screen.findByRole("button", { name: "Saga 0" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Saga 25" })).toBeNull();
    fireEvent.change(screen.getByRole("searchbox", { name: "Buscar una saga…" }), { target: { value: "25" } });
    expect(screen.getByRole("button", { name: "Saga 25" })).toBeInTheDocument();
    fireEvent.change(screen.getByRole("searchbox", { name: "Buscar una saga…" }), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "Ver 20 más" }));
    expect(screen.getByRole("button", { name: "Saga 25" })).toBeInTheDocument();
    apiMock.getCollections.mockResolvedValue({ collections: [] });
  });

  it("apagar un canal desde la lista", async () => {
    const ch = { id: "c1", name: "HubPlay Cine", number: 1, color: "#e50914", template: "cinema", content: {}, enabled: true,
      options: { advance_episodes: false, no_repeat_days: 14, on_the_hour: true } };
    apiMock.getHubTVAdminChannels.mockResolvedValue([ch]);
    apiMock.updateHubTVChannel.mockImplementation(async (_id, c) => c);
    renderPage();
    expect(await screen.findByText("HubPlay Cine")).toBeInTheDocument();
    expect(screen.getByText(/Cine · Toda la biblioteca/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("switch", { name: "Encendido" }));
    await waitFor(() => expect(apiMock.updateHubTVChannel).toHaveBeenCalledWith("c1", expect.objectContaining({ enabled: false })));
  });
});
