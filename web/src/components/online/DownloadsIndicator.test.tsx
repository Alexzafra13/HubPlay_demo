import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";
import { api } from "@/api/client";
import { DownloadsIndicator } from "./DownloadsIndicator";

vi.mock("@/api/client", () => ({
  api: { getOnlineDownloads: vi.fn(), cancelOnlineDownload: vi.fn() },
}));

// El canal de eventos: se guarda el manejador para mandar uno a mano.
const sse: { emit?: (data: string) => void } = {};
vi.mock("@/hooks/useUserEventStream", () => ({
  useUserEventStream: (type: string, onEvent: (d: string) => void) => {
    if (type === "torrent.download") sse.emit = onEvent;
  },
}));

const wrap = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <DownloadsIndicator />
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
    act(() => sse.emit?.(JSON.stringify({ id: "a", name: "Spider-Man (2026)", status: "downloading", bytes_done: 40, bytes_total: 100 })));
    expect(await screen.findByRole("button", { name: /(Descargando|Downloading), 40 %/ })).toBeInTheDocument();
    // Una nueva (lanzada desde otro sitio) aparece también.
    act(() => sse.emit?.(JSON.stringify({ id: "b", name: "Serie S01E02", status: "queued", bytes_done: 0, bytes_total: 0 })));
    expect(await screen.findByRole("button", { name: /2 (descargas|downloads)/ })).toBeInTheDocument();
    expect(vi.mocked(api.getOnlineDownloads).mock.calls.length).toBe(calls);
  });
});
