import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent, act, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import "@/i18n";
import { api } from "@/api/client";
import { subscribeSse } from "@/hooks/eventBus";
import { DownloadsIndicator } from "./DownloadsIndicator";

vi.mock("@/api/client", () => ({
  api: { getOnlineDownloads: vi.fn(), cancelOnlineDownload: vi.fn(), retryOnlineDownload: vi.fn() },
}));

// El canal de eventos: se guarda el manejador para mandar uno a mano.
// Tal como lo escribe el servidor, con su sobre.
vi.mock("@/hooks/eventBus", () => ({ subscribeSse: vi.fn(() => () => undefined) }));
const emit = (job: object) => {
  const call = vi.mocked(subscribeSse).mock.lastCall!;
  expect([call[0], call[2]]).toEqual(["/api/v1/events", "torrent.download"]);
  call[3](JSON.stringify({ type: "torrent.download", data: job }));
};

const wrap = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>
        <DownloadsIndicator />
      </MemoryRouter>
    </QueryClientProvider>,
  );

describe("DownloadsIndicator", () => {
  it("sin descargas no se ve", async () => {
    vi.mocked(api.getOnlineDownloads).mockResolvedValue([]);
    const { container } = wrap();
    await new Promise((r) => setTimeout(r, 20));
    expect(container).toBeEmptyDOMElement();
  });

  it("enseña el progreso de todas en la barra y la lista al pulsarlo", async () => {
    vi.mocked(api.getOnlineDownloads).mockResolvedValue([
      { id: "a", name: "Spider-Man (2026)", status: "downloading", bytes_done: 3 * 1024 ** 3, bytes_total: 4 * 1024 ** 3 },
      { id: "b", name: "Serie S01E02", status: "queued", bytes_done: 0, bytes_total: 0 },
      { id: "c", name: "Rocky (2026)", status: "completed", bytes_done: 1, bytes_total: 1 },
    ]);
    wrap();
    const btn = await screen.findByRole("button", { name: /2 (descargas|downloads), 75 %/ });
    expect(screen.queryByText("Spider-Man (2026)")).toBeNull(); // minimizado
    fireEvent.click(btn);
    expect(screen.getByText("Spider-Man (2026)")).toBeInTheDocument();
    expect(screen.getByText(/En cola|Queued/)).toBeInTheDocument();
    expect(screen.getByText(/En tu biblioteca|In your library/)).toBeInTheDocument();
    // La terminada se puede quitar de la lista.
    expect(screen.getByRole("button", { name: /Quitar de la lista|Remove from the list/ })).toBeInTheDocument();
  });

  it("cuando acaba todo, un ✓ en vez del anillo", async () => {
    vi.mocked(api.getOnlineDownloads).mockResolvedValue([
      { id: "c", name: "Rocky (2026)", status: "completed", bytes_done: 1, bytes_total: 1 },
    ]);
    wrap();
    expect(await screen.findByRole("button", { name: /^(Descargas|Downloads)$/ })).toBeInTheDocument();
  });

  it("el progreso llega por el canal de eventos, sin volver a preguntar", async () => {
    vi.mocked(api.getOnlineDownloads).mockResolvedValue([
      { id: "a", name: "Spider-Man (2026)", status: "downloading", bytes_done: 0, bytes_total: 100 },
    ]);
    wrap();
    await screen.findByRole("button", { name: /(Descargando|Downloading), 0 %/ });
    const calls = vi.mocked(api.getOnlineDownloads).mock.calls.length;
    act(() => emit({ id: "a", name: "Spider-Man (2026)", status: "downloading", bytes_done: 40, bytes_total: 100 }));
    expect(await screen.findByRole("button", { name: /(Descargando|Downloading), 40 %/ })).toBeInTheDocument();
    // Una nueva (lanzada desde otro sitio) aparece también.
    act(() => emit({ id: "b", name: "Serie S01E02", status: "queued", bytes_done: 0, bytes_total: 0 }));
    expect(await screen.findByRole("button", { name: /2 (descargas|downloads)/ })).toBeInTheDocument();
    expect(vi.mocked(api.getOnlineDownloads).mock.calls.length).toBe(calls);
  });
});

describe("descarga fallida", () => {
  it("si se bajó pero no pasó a la biblioteca, lo dice y deja reintentar", async () => {
    vi.mocked(api.getOnlineDownloads).mockResolvedValue([
      { id: "f", name: "x", title: "Sherlock Holmes", status: "failed", bytes_done: 12, bytes_total: 12, retryable: true,
        error: "copy to library: el fichero bajado no está en disco" },
    ]);
    vi.mocked(api.retryOnlineDownload).mockResolvedValue({ id: "g", name: "x", status: "queued", bytes_done: 0, bytes_total: 0 });
    wrap();
    fireEvent.click(await screen.findByRole("button", { name: /^(Descargas|Downloads)$/ }));
    expect(screen.getByText(/no se pudo pasar a la biblioteca|couldn't be moved/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /^(Reintentar|Retry)$/ }));
    await waitFor(() => expect(api.retryOnlineDownload).toHaveBeenCalledWith("f"));
  });
});

describe("descarga parada", () => {
  it("dice que nadie la comparte y lleva a su ficha a elegir otra", async () => {
    vi.mocked(api.getOnlineDownloads).mockResolvedValue([
      { id: "p", name: "x", title: "Sherlock Holmes", status: "downloading", bytes_done: 5, bytes_total: 12, stalled: true, link: "/online/movie/tt1" },
    ]);
    wrap();
    fireEvent.click(await screen.findByRole("button", { name: /(Descargando|Downloading)/ }));
    expect(screen.getByText(/Nadie lo está compartiendo|Nobody is sharing/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Elegir otra fuente|Pick another source/ })).toHaveAttribute("href", "/online/movie/tt1");
  });
});

describe("withSpeed", () => {
  it("saca la velocidad de dos eventos y la suaviza", async () => {
    const { withSpeed } = await import("@/api/hooks/online");
    const base = { id: "a", name: "x", status: "downloading" as const, bytes_total: 100 << 20 };
    const first = withSpeed({ ...base, bytes_done: 0 }, undefined, 1000);
    expect(first.speed).toBeUndefined();
    const second = withSpeed({ ...base, bytes_done: 10 << 20 }, first, 2000);
    expect(second.speed).toBe(10 << 20); // 10 MB en 1 s
    const third = withSpeed({ ...base, bytes_done: 10 << 20 }, second, 3000); // un segundo parado
    expect(third.speed).toBeCloseTo((10 << 20) * 0.7);
  });
});
