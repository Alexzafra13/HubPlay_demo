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
    checkOnlineDownload: vi.fn(),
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
        { key: "a", addon: "T", label: "720p poco", web_ready: true, torrent: true, size: 700 * 1024 ** 2, seeders: 3, langs: ["eng"],
          quality: { resolution: "720p", source: "WEBRip" }, audio_langs: [] },
        { key: "b", addon: "T", label: "1080p CAKES", web_ready: true, torrent: true, size: 3 * 1024 ** 3, seeders: 235, langs: ["eng"],
          quality: { resolution: "1080p", source: "WEB-DL", codec: "H.264", audio: "DD+" }, audio_langs: ["spa", "eng"],
          release: "Peli.2026.1080p.WEB-DL.DDP5.1.H.264-CAKES.mkv" },
        { key: "c", addon: "RD", label: "Enlace debrid", web_ready: true },
      ],
      limited: [],
      found: 73,
      dropped: { no_disk: 70 },
      failed: [],
    });
    vi.mocked(api.downloadOnline).mockResolvedValue({ id: "j1", name: "Serie S01E02", status: "queued", bytes_done: 0, bytes_total: 0 });
    vi.mocked(api.checkOnlineDownload).mockResolvedValue({ height: 1080, resolution: "1080p", audio: ["spa", "eng"], lang_ok: true, resolution_ok: true });
    const onStarted = vi.fn();
    const onClose = vi.fn();
    wrap(<DownloadSheet open type="series" id="tt1:1:2" label="Serie · T1 · E2" onClose={onClose} onStarted={onStarted} />);
    expect(await screen.findByText("WEB-DL · H.264 · DD+")).toBeInTheDocument();
    // De entrada solo la que confirma audio en tu idioma; las otras, con el botón.
    expect(screen.queryByText(/sin confirmar|not confirmed/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Ver 2 más|Show 2 more/ }));
    expect(api.getOnlineStreams).toHaveBeenCalledWith("series", "tt1:1:2", true); // todas, en cualquier idioma
    expect(screen.getByText("3.0 GB")).toBeInTheDocument();
    expect(screen.getByText(/Muy rápida|Very fast/)).toBeInTheDocument();
    expect(screen.getByText(/Audio: (Español, Inglés|Spanish, English)/)).toBeInTheDocument();
    expect(screen.getAllByText(/sin confirmar|not confirmed/)).toHaveLength(2); // la de 720p y el enlace
    expect(screen.getByText(/Recomendada|Recommended/)).toBeInTheDocument();
    expect(screen.getByText("Peli.2026.1080p.WEB-DL.DDP5.1.H.264-CAKES.mkv")).toBeInTheDocument();
    // Filtro por calidad.
    fireEvent.click(screen.getByRole("button", { name: "720p · 1" }));
    expect(screen.queryByText("WEB-DL · H.264 · DD+")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /(Todas|All) · 3/ }));
    // La más compartida primero; el enlace sin botón.
    const buttons = screen.getAllByRole("button", { name: /Descargar esta fuente|Download this source/ });
    expect(buttons).toHaveLength(2);
    expect(screen.getByText(/Solo torrents|Torrents only/)).toBeInTheDocument();
    expect(screen.getByText(/70 (fuentes ocultas|sources hidden)/)).toBeInTheDocument();
    fireEvent.click(buttons[0]);
    await waitFor(() => expect(onStarted).toHaveBeenCalledWith("j1"));
    expect(api.checkOnlineDownload).toHaveBeenCalledWith(expect.objectContaining({ key: "b", resolution: "1080p" }));
    expect(api.downloadOnline).toHaveBeenCalledWith({ type: "series", id: "tt1:1:2", key: "b" });
    expect(onClose).toHaveBeenCalled();
  });

  it("si ninguna confirma audio en tu idioma lo dice, y las otras siguen a un botón", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue({
      candidates: [
        { key: "x", addon: "T", label: "x", web_ready: true, torrent: true, seeders: 40, quality: { resolution: "2160p" }, audio_langs: ["fre"] },
      ],
      limited: [],
      found: 1,
      dropped: {},
      failed: [],
    });
    wrap(<DownloadSheet open type="movie" id="tt1" label="Peli" onClose={() => {}} onStarted={() => {}} />);
    expect(await screen.findByText(/Ninguna fuente confirma audio|No source confirms/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Descargar esta fuente|Download this source/ })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Ver 1 más|Show 1 more/ }));
    expect(screen.getByRole("button", { name: /Descargar esta fuente|Download this source/ })).toBeInTheDocument();
  });

  it("si el fichero no es lo que dice su nombre, avisa antes de descargar y deja elegir", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue({
      candidates: [
        { key: "m", addon: "T", label: "x", web_ready: true, torrent: true, seeders: 40, quality: { resolution: "2160p" },
          audio_langs: ["spa", "eng"] },
      ],
      limited: [],
      found: 1,
      dropped: {},
      failed: [],
    });
    vi.mocked(api.checkOnlineDownload).mockResolvedValue({ height: 1080, resolution: "1080p", audio: ["eng"], lang_ok: false, resolution_ok: false });
    vi.mocked(api.downloadOnline).mockClear();
    vi.mocked(api.downloadOnline).mockResolvedValue({ id: "j9", name: "x", status: "queued", bytes_done: 0, bytes_total: 0 });
    const onStarted = vi.fn();
    wrap(<DownloadSheet open type="movie" id="tt1" label="Peli" onClose={() => {}} onStarted={onStarted} />);
    fireEvent.click(await screen.findByRole("button", { name: /Descargar esta fuente|Download this source/ }));
    expect(await screen.findByText(/En realidad es 1080p|It is actually 1080p/)).toBeInTheDocument();
    expect(screen.getByText(/Su audio es: (Inglés|English)|Its audio is: (Inglés|English)/)).toBeInTheDocument();
    expect(api.downloadOnline).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: /Descargar igualmente|Download anyway/ }));
    await waitFor(() => expect(onStarted).toHaveBeenCalledWith("j9"));
  });

  it("enseña cómo va y deja cancelarla", async () => {
    vi.mocked(api.getOnlineDownloads).mockResolvedValue([
      { id: "j1", name: "Serie S01E02", status: "downloading", bytes_done: 512 * 1024 ** 2, bytes_total: 1024 ** 3 },
      { id: "otra", name: "De otra ficha", status: "downloading", bytes_done: 0, bytes_total: 1 },
      { id: "j2", name: "Serie S01E03", status: "queued", bytes_done: 0, bytes_total: 0 },
    ]);
    wrap(<DownloadProgress ids={["j1", "j2"]} />);
    expect(await screen.findByText("Serie S01E02")).toBeInTheDocument();
    expect(screen.getByText(/50 % (de|of) 1\.0 GB/)).toBeInTheDocument();
    expect(screen.queryByText("De otra ficha")).toBeNull();
    expect(screen.getByText(/En cola|Queued/)).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole("button", { name: /Cancelar la descarga|Cancel the download/ })[0]);
    await waitFor(() => expect(api.cancelOnlineDownload).toHaveBeenCalledWith("j1"));
  });
});
