import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";
import { api } from "@/api/client";
import { DownloadSheet } from "./DownloadSheet";
import { DownloadProgress } from "./DownloadProgress";

vi.mock("@/api/client", () => ({
  api: {
    getOnlineStreams: vi.fn(),
    downloadOnline: vi.fn(),
    getOnlineDownloads: vi.fn(),
    cancelOnlineDownload: vi.fn().mockResolvedValue(undefined),
    getMyPreferences: vi.fn().mockResolvedValue({}),
  },
}));

const wrap = (ui: React.ReactNode) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

describe("Descargar a la biblioteca", () => {
  it("lista las fuentes con su peso y pares, también de otros idiomas, y descarga la elegida", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue({
      candidates: [
        { key: "a", addon: "T", label: "720p poco", web_ready: true, torrent: true, size: 700 * 1024 ** 2, seeders: 3, langs: ["eng"] },
        { key: "b", addon: "T", label: "1080p CAKES", web_ready: true, torrent: true, size: 3 * 1024 ** 3, seeders: 235, langs: ["eng"] },
        { key: "c", addon: "RD", label: "Enlace debrid", web_ready: true },
      ],
      limited: [],
      found: 73,
      dropped: { no_disk: 70 },
      failed: [],
    });
    vi.mocked(api.downloadOnline).mockResolvedValue({ id: "j1", name: "Serie S01E02", status: "queued", bytes_done: 0, bytes_total: 0 });
    const onStarted = vi.fn();
    const onClose = vi.fn();
    wrap(<DownloadSheet open type="series" id="tt1:1:2" label="Serie · T1 · E2" onClose={onClose} onStarted={onStarted} />);
    expect(await screen.findByText("1080p CAKES")).toBeInTheDocument();
    expect(api.getOnlineStreams).toHaveBeenCalledWith("series", "tt1:1:2", true); // todas, en cualquier idioma
    expect(screen.getByText(/3\.0 GB · 235 (pares|peers)/)).toBeInTheDocument();
    // La más compartida primero; el enlace sin botón.
    const buttons = screen.getAllByRole("button", { name: /Descargar esta fuente|Download this source/ });
    expect(buttons).toHaveLength(2);
    expect(screen.getByText(/Solo torrents|Torrents only/)).toBeInTheDocument();
    expect(screen.getByText(/70 (fuentes ocultas|sources hidden)/)).toBeInTheDocument();
    fireEvent.click(buttons[0]);
    await waitFor(() => expect(onStarted).toHaveBeenCalledWith("j1"));
    expect(api.downloadOnline).toHaveBeenCalledWith({ type: "series", id: "tt1:1:2", key: "b" });
    expect(onClose).toHaveBeenCalled();
  });

  it("enseña cómo va y deja cancelarla", async () => {
    vi.mocked(api.getOnlineDownloads).mockResolvedValue([
      { id: "j1", name: "Serie S01E02", status: "downloading", bytes_done: 512 * 1024 ** 2, bytes_total: 1024 ** 3 },
      { id: "otra", name: "De otra ficha", status: "downloading", bytes_done: 0, bytes_total: 1 },
      { id: "j2", name: "Serie S01E03", status: "queued", bytes_done: 0, bytes_total: 0 },
    ]);
    wrap(<DownloadProgress ids={["j1", "j2"]} />);
    expect(await screen.findByText("Serie S01E02")).toBeInTheDocument();
    expect(screen.getByText(/50 % · 512\.0 MB \/ 1\.0 GB/)).toBeInTheDocument();
    expect(screen.queryByText("De otra ficha")).toBeNull();
    expect(screen.getByText(/En cola|Queued/)).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole("button", { name: /Cancelar la descarga|Cancel the download/ })[0]);
    await waitFor(() => expect(api.cancelOnlineDownload).toHaveBeenCalledWith("j1"));
  });
});
