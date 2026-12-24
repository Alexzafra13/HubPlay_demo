import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import "@/i18n";
import { AddonsPanel } from "./AddonsPanel";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({
  api: {
    listAddons: vi.fn(),
    addAddon: vi.fn(),
    deleteAddon: vi.fn(),
    getAddonTorrents: vi.fn(),
    setAddonTorrents: vi.fn(),
    setAddonTorrentUpload: vi.fn(),
    getSourceLanguages: vi.fn(),
    setSourceLanguages: vi.fn(),
  },
}));

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  return <QueryClientProvider client={qc}>{ui}</QueryClientProvider>;
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.mocked(api.getAddonTorrents).mockResolvedValue({ enabled: false, locked: false });
  vi.mocked(api.getSourceLanguages).mockResolvedValue({ languages: [], available: ["spa", "lat", "eng"] });
  vi.mocked(api.listAddons).mockResolvedValue([
    {
      manifest_url: "https://v3-cinemeta.strem.io/manifest.json",
      name: "Cinemeta",
      resources: ["catalog", "meta", "addon_catalog"],
      builtin: true,
    },
    {
      manifest_url: "https://fuente.example/apikey=SECRETO/manifest.json",
      name: "Fuente",
      resources: ["stream"],
      builtin: false,
    },
  ]);
});

describe("AddonsPanel", () => {
  it("lista las fuentes sin enseñar la configuración de la ruta", async () => {
    render(wrap(<AddonsPanel />));
    expect(await screen.findByText("Cinemeta")).toBeInTheDocument();
    expect(screen.getByText("Fuente")).toBeInTheDocument();
    expect(screen.getByText(/fuente\.example · Streaming/)).toBeInTheDocument();
    expect(screen.queryByText(/SECRETO/)).toBeNull();
    expect(screen.queryByText(/addon_catalog/)).toBeNull();
    // La del yaml no se quita desde aquí.
    expect(screen.queryByRole("button", { name: /(Quitar|Remove) Cinemeta/ })).toBeNull();
    expect(screen.getByRole("button", { name: /(Quitar|Remove) Fuente/ })).toBeInTheDocument();
  });

  it("pegar la URL y guardar la añade a la lista", async () => {
    vi.mocked(api.addAddon).mockResolvedValue({
      manifest_url: "https://nueva.example/manifest.json",
      name: "Nueva",
      resources: ["stream"],
      builtin: false,
    });
    const user = userEvent.setup();
    render(wrap(<AddonsPanel />));
    await user.type(await screen.findByLabelText(/añadir fuente de streaming|add streaming source/i), "https://nueva.example/manifest.json");
    await user.click(screen.getByRole("button", { name: /^(Añadir|Add)$/ }));
    expect(api.addAddon).toHaveBeenCalledWith("https://nueva.example/manifest.json");
    expect(await screen.findByText("Nueva")).toBeInTheDocument();
    expect(screen.getByLabelText(/añadir fuente de streaming|add streaming source/i)).toHaveValue("");
  });

  it("una cuenta Xtream sale, pero se quita en su lista de TV", async () => {
    vi.mocked(api.listAddons).mockResolvedValue([
      { manifest_url: "xtream:l1", name: "Mi cuenta", resources: ["catalog", "meta", "stream"], builtin: false, local: true },
    ]);
    render(wrap(<AddonsPanel />));
    expect(await screen.findByText("Mi cuenta")).toBeInTheDocument();
    expect(screen.getByText(/Cuenta Xtream|Xtream account/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Mi cuenta/ })).not.toBeInTheDocument();
  });

  it("si el servidor la rechaza, el motivo sale junto al campo", async () => {
    vi.mocked(api.addAddon).mockRejectedValue(new Error("No se pudo leer el manifest: status 404"));
    const user = userEvent.setup();
    render(wrap(<AddonsPanel />));
    const field = await screen.findByLabelText(/añadir fuente de streaming|add streaming source/i);
    await user.type(field, "https://mala.example/manifest.json");
    await user.click(screen.getByRole("button", { name: /^(Añadir|Add)$/ }));
    expect(await screen.findByRole("alert")).toHaveTextContent("status 404");
    expect(field).toHaveAttribute("aria-invalid", "true");
  });
  it("avisa de lo que da cada fuente: debrid o solo torrents", async () => {
    vi.mocked(api.listAddons).mockResolvedValue([
      { manifest_url: "https://a.example/manifest.json", name: "Torrentio", resources: ["stream"], builtin: false, kind: "torrents" },
      { manifest_url: "https://b.example/manifest.json", name: "Torrentio RD", resources: ["stream"], builtin: false, kind: "debrid" },
    ]);
    render(wrap(<AddonsPanel />));
    expect(await screen.findByText(/no los reproduce|doesn't play them/)).toBeInTheDocument();
    expect(screen.getByText(/Debrid:/)).toBeInTheDocument();
  });

  it("dice desde cuándo no responde un add-on y por qué, y cuándo respondió", async () => {
    vi.mocked(api.listAddons).mockResolvedValue([
      {
        manifest_url: "https://torrentio.example/manifest.json",
        name: "Torrentio",
        resources: ["stream"],
        builtin: false,
        error: "tls: failed to verify certificate",
        health: { failing: true, reason: "tls", last_error_at: "2026-12-20T16:13:00Z", last_ok: "2026-12-20T15:15:00Z" },
      },
    ]);
    render(wrap(<AddonsPanel />));
    expect(await screen.findByText(/bloqueo de la operadora|ISP blocking/)).toBeInTheDocument();
    expect(screen.getByText(/Última vez que respondió|Last answered/)).toBeInTheDocument();
  });

  it("con el motor encendido dice si el puerto está abierto y deja cambiar la subida", async () => {
    vi.mocked(api.getAddonTorrents).mockResolvedValue({
      enabled: true,
      locked: false,
      upload: "low",
      net: { port: 42069, peered_at: "2026-12-21T10:00:00Z" },
    });
    vi.mocked(api.setAddonTorrentUpload).mockResolvedValue({ enabled: true, locked: false, upload: "medium", net: { port: 42069 } });
    vi.mocked(api.listAddons).mockResolvedValue([]);
    render(wrap(<AddonsPanel />));
    expect(await screen.findByText(/42069 parece cerrado|42069 looks closed/)).toBeInTheDocument();
    expect(screen.getByText(/Ábrelo en el router|Open it in your router/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Subida mientras descarga|Upload while downloading/ }));
    await userEvent.click(await screen.findByRole("menuitemradio", { name: /Media|Medium/ }));
    await waitFor(() => expect(api.setAddonTorrentUpload).toHaveBeenCalledWith("medium"));
  });

  it("con motor torrent dice que se ven por el servidor", async () => {
    vi.mocked(api.listAddons).mockResolvedValue([
      { manifest_url: "https://a.example/manifest.json", name: "Torrentio", resources: ["stream"], builtin: false, kind: "torrents", torrent_engine: true },
    ]);
    render(wrap(<AddonsPanel />));
    expect(await screen.findByText(/motor del servidor|server's engine/)).toBeInTheDocument();
  });
  it("el motor de torrents se enciende desde aquí, avisando antes de la IP", async () => {
    vi.mocked(api.setAddonTorrents).mockResolvedValue({ enabled: true, locked: false });
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    const user = userEvent.setup();
    render(wrap(<AddonsPanel />));
    const sw = await screen.findByRole("switch", { name: /Ver torrents en el servidor|Play torrents on the server/ });

    await user.click(sw); // dice que no al aviso: nada
    expect(api.setAddonTorrents).not.toHaveBeenCalled();
    await user.click(sw);
    expect(api.setAddonTorrents).toHaveBeenCalledWith(true);
    expect(confirm).toHaveBeenCalledTimes(2);
  });

  it("encendido en el yaml no se puede apagar aquí", async () => {
    vi.mocked(api.getAddonTorrents).mockResolvedValue({ enabled: true, locked: true });
    render(wrap(<AddonsPanel />));
    expect(await screen.findByRole("switch", { name: /Ver torrents en el servidor|Play torrents on the server/ })).toBeDisabled();
  });
  it("se elige ver solo fuentes en castellano", async () => {
    vi.mocked(api.setSourceLanguages).mockResolvedValue({ languages: ["spa"], available: ["spa", "lat", "eng"] });
    const user = userEvent.setup();
    render(wrap(<AddonsPanel />));
    const es = await screen.findByRole("button", { name: /^(Castellano|Castilian Spanish)$/ });
    expect(es).toHaveAttribute("aria-pressed", "false");
    await user.click(es);
    expect(api.setSourceLanguages).toHaveBeenCalledWith(["spa"]);
    expect(screen.getByRole("button", { name: /Español latino|Latin American Spanish/ })).toHaveAttribute("aria-pressed", "false");
    expect(await screen.findByRole("button", { name: /^(Castellano|Castilian Spanish)$/ })).toHaveAttribute("aria-pressed", "true");
  });
});
