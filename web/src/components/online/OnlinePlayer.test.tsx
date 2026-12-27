import type { OnlineStreams, StreamCandidate } from "@/api/types";
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import i18n from "@/i18n";
import { OnlinePlayer } from "./OnlinePlayer";
import { STALL_MS, TORRENT_STALL_MS } from "./onlinePhase";
import { api } from "@/api/client";
import { ApiError } from "@/api/types";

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
    getOnlineStreams: vi.fn(),
    addonPlay: vi.fn(),
    addonStop: vi.fn().mockResolvedValue(undefined),
    getMyPreferences: vi.fn().mockResolvedValue({}),
    putOnlineProgress: vi.fn().mockResolvedValue(undefined),
  },
}));

// hls.js de mentira: guarda cada instancia para disparar sus errores.
const hlsMock = vi.hoisted(() => ({ instances: [] as Array<Record<string, unknown>> }));
vi.mock("hls.js", () => {
  class FakeHls {
    static isSupported = () => true;
    static Events = { ERROR: "hlsError", MANIFEST_PARSED: "hlsManifestParsed" };
    static ErrorTypes = { MEDIA_ERROR: "mediaError", NETWORK_ERROR: "networkError" };
    handlers: Record<string, (e: string, d: unknown) => void> = {};
    loadSource = vi.fn();
    attachMedia = vi.fn();
    recoverMediaError = vi.fn();
    destroy = vi.fn();
    audioTracks: Array<{ name: string; lang: string }> = [];
    audioTrack = 0;
    config: Record<string, unknown>;
    constructor(config: Record<string, unknown>) {
      this.config = config;
      hlsMock.instances.push(this as unknown as Record<string, unknown>);
    }
    on(ev: string, fn: (e: string, d: unknown) => void) {
      this.handlers[ev] = fn;
    }
    emit(data: unknown) {
      this.handlers.hlsError("hlsError", data);
    }
    parsed(tracks: Array<{ name: string; lang: string }>) {
      this.audioTracks = tracks;
      this.handlers.hlsManifestParsed("hlsManifestParsed", {});
    }
  }
  return { default: FakeHls };
});

const cands = ["a", "b", "c"].map((k) => ({ key: k, addon: `Add-on ${k}`, label: `${k}-1080p`, web_ready: true }));

beforeEach(() => {
  vi.clearAllMocks();
  hlsMock.instances.length = 0;
  vi.spyOn(HTMLMediaElement.prototype, "play").mockResolvedValue(undefined);
  vi.spyOn(HTMLMediaElement.prototype, "load").mockImplementation(() => {});
});
afterEach(async () => {
  vi.useRealTimers();
  await i18n.changeLanguage("en");
});

function renderPlayer(lang?: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <OnlinePlayer type="movie" id="tt1" title="Peli" lang={lang} onClose={() => {}} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("OnlinePlayer", () => {
  it("sin ninguna en el idioma, pasa sola a las de otros idiomas y lo dice", async () => {
    vi.mocked(api.getOnlineStreams).mockImplementation((_t, _id, anyLang) =>
      Promise.resolve(
        anyLang ? streamList(cands.slice(0, 1)) : streamList([], { found: 47, dropped: { language: 34, torrents_off: 13 } }),
      ),
    );
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "direct", url: "/s/a" });
    renderPlayer();
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));
    expect(api.getOnlineStreams).toHaveBeenLastCalledWith("movie", "tt1", true);
    expect(vi.mocked(api.addonPlay).mock.calls[0][1]).toEqual(expect.objectContaining({ any_lang: 1 }));
    expect(screen.getByText(/va en otro idioma|playing another language/)).toBeInTheDocument();
  });

  it("si la única en el idioma no tiene pares, sigue sola con las de otros idiomas", async () => {
    vi.mocked(api.getOnlineStreams).mockImplementation((_t, _id, anyLang) =>
      Promise.resolve(
        // El servidor ya no da la muerta (dropped.dead) en la lista nueva.
        anyLang ? streamList([cands[1]], { dropped: { dead: 1 } }) : streamList([cands[0]], { found: 41, dropped: { language: 40 } }),
      ),
    );
    vi.mocked(api.addonPlay).mockImplementation((key) =>
      key === "a"
        ? Promise.reject(new ApiError(502, { error: { code: "SOURCE_FAILED", message: "torrentstream: sin pares: no llega nada del fichero" } }))
        : Promise.resolve({ mode: "direct", url: `/s/${key}` }),
    );
    renderPlayer("spa");
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b"));
    expect(vi.mocked(api.addonPlay).mock.calls.filter((c) => c[0] === "a")).toHaveLength(1);
  });

  it("si todas resultan en otro idioma, sigue en otro idioma y caduca la lista guardada", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 2)));
    vi.mocked(api.addonPlay).mockImplementation((key, opts) =>
      opts?.any_lang
        ? Promise.resolve({ mode: "direct", url: `/s/${key}` })
        : Promise.reject(new ApiError(422, { error: { code: "WRONG_LANGUAGE", message: "esta fuente solo tiene: eng" } })),
    );
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <OnlinePlayer type="movie" id="tt1" title="Peli" lang="spa" onClose={() => {}} />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));
    expect(qc.getQueryState(["online", "streams", "movie", "tt1"])?.isInvalidated).toBe(true);
  });

  it("si no se pudo hablar con el add-on, lo dice (no que no tenga el título)", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([], { found: 0, failed: [{ addon: "Torrentio", reason: "tls" }] }));
    renderPlayer();
    expect(await screen.findByText(/Torrentio (no responde|is not answering).*(operadora|ISP)/)).toBeInTheDocument();
    expect(screen.queryByText(/Ninguna fuente de streaming|No streaming source/)).toBeNull();
    expect(screen.getByRole("button", { name: /Reintentar|Retry/ })).toBeInTheDocument();
  });

  it("con el cupo de torrents del servidor lleno no prueba más fuentes y lo dice", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 3)));
    vi.mocked(api.addonPlay).mockImplementation(() =>
      Promise.reject(new ApiError(503, { error: { code: "TORRENTS_BUSY", message: "demasiados" } })),
    );
    renderPlayer();
    expect(await screen.findByText(/demasiados torrents|too many torrents/)).toBeInTheDocument();
    expect(api.addonPlay).toHaveBeenCalledTimes(1);
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "direct", url: "/s/a" });
    fireEvent.click(screen.getByRole("button", { name: /Reintentar|Retry/ }));
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));
  });

  it("si el add-on no lo tiene, lo dice tal cual", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([]));
    renderPlayer();
    expect(await screen.findByText(/Ninguna fuente de streaming|No streaming source/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /otro idioma|another language/ })).toBeNull();
  });

  it("si una fuente falla (API o vídeo) pasa a la siguiente y avisa al acabar", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands));
    vi.mocked(api.addonPlay).mockImplementation((key) =>
      key === "a" ? Promise.reject(new Error("502")) : Promise.resolve({ mode: "direct", url: `/s/${key}` }),
    );
    renderPlayer();

    // "a" falla en el servidor → "b" se engancha al vídeo.
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b"));
    expect(screen.getByText(/2 (de|of) 3 · Add-on b · b-1080p/)).toBeInTheDocument();

    // El vídeo de "b" da error → "c".
    fireEvent.error(screen.getByTestId("online-video"));
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/c"));

    // "c" también → se acabó la lista.
    fireEvent.error(screen.getByTestId("online-video"));
    expect(await screen.findByText(/Ninguna fuente ha funcionado|No source worked/)).toBeInTheDocument();
    expect(api.addonPlay).toHaveBeenCalledTimes(3);
  });

  it("con un torrent, dice cuál pedirá después para que el servidor lo vaya abriendo", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.map((c) => ({ ...c, torrent: c.key !== "c" }))));
    vi.mocked(api.addonPlay).mockImplementation((key) =>
      key === "a" ? Promise.reject(new Error("502")) : Promise.resolve({ mode: "direct", url: `/s/${key}` }),
    );
    renderPlayer();
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b"));
    // "c" es un enlace: arranca al momento, no hace falta adelantarlo.
    expect(vi.mocked(api.addonPlay).mock.calls.map(([key, opts]) => [key, opts?.next])).toEqual([["a", "b"], ["b", undefined]]);
  });

  it("si la fuente se cae a mitad, la siguiente sigue en el mismo punto", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands));
    vi.mocked(api.addonPlay).mockImplementation((key) =>
      key === "a"
        ? Promise.resolve({ mode: "hls", url: "/h/a", duration: 7200, start: 3000 })
        : Promise.resolve({ mode: "direct", url: `/s/${key}` }),
    );
    renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    const video = screen.getByTestId("online-video") as HTMLVideoElement;
    video.currentTime = 600; // 3000 + 600 en la película

    act(() => (hlsMock.instances[0] as unknown as { emit: (d: unknown) => void }).emit({ fatal: true, type: "networkError" }));
    await waitFor(() => expect(api.addonPlay).toHaveBeenCalledTimes(2));
    expect(vi.mocked(api.addonPlay).mock.calls[1]).toEqual(["b", expect.objectContaining({ start: 3600 }), undefined]);

    // "b" va directa: el servidor no salta, lo hace el <video>.
    await waitFor(() => expect(video).toHaveAttribute("src", "/s/b"));
    video.currentTime = 0;
    fireEvent(video, new Event("loadedmetadata"));
    expect(video.currentTime).toBe(3600);
  });

  it("Reintentar vuelve a pedir las fuentes (las claves pudieron caducar)", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValueOnce(streamList(cands.slice(0, 1)));
    vi.mocked(api.getOnlineStreams).mockResolvedValueOnce(streamList([cands[2]]));
    vi.mocked(api.addonPlay).mockImplementation((key) =>
      key === "a" ? Promise.reject(new Error("404")) : Promise.resolve({ mode: "direct", url: `/s/${key}` }),
    );
    renderPlayer();
    fireEvent.click(await screen.findByRole("button", { name: /Reintentar|Retry/ }));
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/c"));
    expect(api.getOnlineStreams).toHaveBeenCalledTimes(2);
  });

  it("sin GPU, si solo quedan fuentes por convertir, ofrece convertir igualmente", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 2)));
    vi.mocked(api.addonPlay).mockImplementation((key, opts) => {
      if (key === "a" && opts?.reencode) return Promise.resolve({ mode: "hls", url: "/h/a" });
      if (key === "a") return Promise.reject(new ApiError(422, { error: { code: "NEEDS_TRANSCODE", message: "x" } }));
      return Promise.reject(new Error("502"));
    });
    renderPlayer();
    fireEvent.click(await screen.findByRole("button", { name: /Convertir igualmente|Convert anyway/ }));
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    expect(vi.mocked(api.addonPlay).mock.calls.at(-1)).toEqual(["a", expect.objectContaining({ reencode: 1 }), undefined]);
  });

  it("sin fuentes por convertir no ofrece convertir", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockRejectedValue(new Error("502"));
    renderPlayer();
    expect(await screen.findByText(/Ninguna fuente ha funcionado|No source worked/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Convertir igualmente|Convert anyway/ })).not.toBeInTheDocument();
  });

  it("al cerrar para la conversión del servidor (no la lista del add-on)", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "hls", url: "/api/v1/addons/hls/a1b3600/index.m3u8" });
    const { unmount } = renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    unmount();
    expect(api.addonStop).toHaveBeenCalledWith("a1b3600");

    vi.mocked(api.addonStop).mockClear();
    // Cerrar la pestaña o la app: pagehide, una sola vez.
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "hls", url: "/api/v1/addons/hls/b2/index.m3u8" });
    const third = renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(2));
    window.dispatchEvent(new Event("pagehide"));
    expect(api.addonStop).toHaveBeenCalledWith("b2");
    third.unmount();
    expect(api.addonStop).toHaveBeenCalledTimes(1);

    vi.mocked(api.addonStop).mockClear();
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "hls", url: "/api/v1/addons/m3u8/a/index.m3u8" });
    const second = renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(3));
    second.unmount();
    expect(api.addonStop).not.toHaveBeenCalled();
  });

  it("al cerrar un torrent en directo también lo suelta", async () => {
    const [first] = cands;
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([{ ...first, torrent: true }]));
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "direct", url: `/api/v1/addons/stream/${first.key}` });
    const { container, unmount } = renderPlayer();
    await waitFor(() => expect(container.querySelector("video")?.getAttribute("src")).toContain("/addons/stream/"));
    vi.mocked(api.addonStop).mockClear();
    unmount();
    expect(api.addonStop).toHaveBeenCalledWith(first.key);
  });

  it("avisa si la fuente no tiene audio en el idioma elegido", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockResolvedValue({
      mode: "direct",
      url: "/s/a",
      audio: [{ index: 0, language: "eng", codec: "aac" }],
    });
    renderPlayer("spa");
    expect(await screen.findByRole("status")).toHaveTextContent(/no tiene audio en|has no/i);
  });

  it("no vuelve a pedir la fuente si cambia el idioma mientras se pide", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    let resolve: (v: { mode: "direct"; url: string }) => void = () => {};
    vi.mocked(api.addonPlay).mockImplementation(() => new Promise((r) => (resolve = r)));
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const ui = (lang: string) => (
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <OnlinePlayer type="movie" id="tt1" title="Peli" lang={lang} onClose={() => {}} />
        </MemoryRouter>
      </QueryClientProvider>
    );
    const { rerender } = render(ui("eng"));
    await waitFor(() => expect(api.addonPlay).toHaveBeenCalledTimes(1));
    rerender(ui("spa")); // llegan los ajustes
    act(() => resolve({ mode: "direct", url: "/s/a" }));
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));
    expect(api.addonPlay).toHaveBeenCalledTimes(1);
  });

  it("fuente de corrido: el salto se queda en lo convertido y no abre otra conversión", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "hls", url: "/api/v1/addons/hls/s1/index.m3u8", duration: 7200, sequential: true });
    renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    const video = screen.getByTestId("online-video") as HTMLVideoElement;
    Object.defineProperty(video, "duration", { value: 20, configurable: true });
    video.currentTime = 15;
    fireEvent.click(screen.getAllByRole("button", { name: /Avanzar 10|Forward 10/i })[0]);
    expect(video.currentTime).toBe(19);
    expect(api.addonPlay).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/no deja saltar|can't skip/)).toBeInTheDocument();
  });

  it("prueba primero las fuentes del idioma elegido en la ficha", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([
        { ...cands[0], langs: ["hin", "eng"] },
        { ...cands[1], langs: ["spa"] },
      ]));
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "direct", url: "/s/x" });
    renderPlayer("spa");
    await waitFor(() => expect(api.addonPlay).toHaveBeenCalled());
    expect(vi.mocked(api.addonPlay).mock.calls[0][0]).toBe("b");
    expect(vi.mocked(api.addonPlay).mock.calls[0][1]).toMatchObject({ lang: "spa" });
  });

  it("una fuente que no carga en STALL_MS cuenta como caída", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 2)));
    vi.mocked(api.addonPlay).mockImplementation((key) => Promise.resolve({ mode: "direct", url: `/s/${key}` }));
    renderPlayer();
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));

    await act(async () => {
      vi.advanceTimersByTime(STALL_MS + 10);
    });
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b"));

    // Esta sí carga: el temporizador se cancela y no se salta.
    fireEvent(screen.getByTestId("online-video"), new Event("loadeddata"));
    await act(async () => {
      vi.advanceTimersByTime(STALL_MS + 10);
    });
    expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b");
  });

  it("si a mitad deja de llegar, pasa a la siguiente donde iba; en pausa no", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 2)));
    vi.mocked(api.addonPlay).mockImplementation((key) => Promise.resolve({ mode: "direct", url: `/s/${key}` }));
    renderPlayer();
    const video = await screen.findByTestId<HTMLVideoElement>("online-video");
    await waitFor(() => expect(video).toHaveAttribute("src", "/s/a"));
    fireEvent(video, new Event("loadeddata"));
    video.currentTime = 1200;
    const wait = (ms: number) => act(async () => void vi.advanceTimersByTime(ms));

    fireEvent(video, new Event("waiting"));
    fireEvent(video, new Event("pause"));
    await wait(STALL_MS + 10);
    expect(video).toHaveAttribute("src", "/s/a");

    fireEvent(video, new Event("waiting"));
    await wait(STALL_MS + 10);
    await waitFor(() => expect(video).toHaveAttribute("src", "/s/b"));
    expect(vi.mocked(api.addonPlay).mock.calls.at(-1)?.[1]).toEqual(expect.objectContaining({ start: 1200, why: "atasco" }));
  });

  it("salto atrás a un trozo borrado por falta de disco: la misma fuente desde ahí", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 2)));
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "hls", url: "/api/v1/addons/hls/a/index.m3u8", duration: 7200, start: 100 });
    renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    screen.getByTestId<HTMLVideoElement>("online-video").currentTime = 50;
    act(() =>
      (hlsMock.instances[0] as unknown as { emit: (d: unknown) => void }).emit({
        fatal: false, type: "networkError", response: { code: 410 },
      }),
    );
    await waitFor(() => expect(api.addonPlay).toHaveBeenCalledTimes(2));
    expect(vi.mocked(api.addonPlay).mock.calls[1].slice(0, 2)).toEqual(["a", expect.objectContaining({ start: 150, why: "salto" })]);
  });

  it("un torrent tiene más margen para arrancar y se pide esperando más", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([{ ...cands[0], torrent: true }, cands[1]]));
    vi.mocked(api.addonPlay).mockImplementation((key) => Promise.resolve({ mode: "direct", url: `/s/${key}` }));
    renderPlayer();
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));
    expect(vi.mocked(api.addonPlay).mock.calls[0][2]).toBe(true);

    await act(async () => {
      vi.advanceTimersByTime(STALL_MS + 10);
    });
    expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a");
    await act(async () => {
      vi.advanceTimersByTime(TORRENT_STALL_MS - STALL_MS);
    });
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b"));
  });

  it("si un add-on está limitando no dice 'sin fuentes' y deja reintentar", async () => {
    vi.mocked(api.getOnlineStreams)
      .mockResolvedValueOnce(streamList([], { limited: [{ addon: "Torrentio", retry_in: 30 }] }))
      .mockResolvedValueOnce(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockImplementation((key) => Promise.resolve({ mode: "direct", url: `/s/${key}` }));
    renderPlayer();
    expect(await screen.findByText(/Torrentio.*(limitando|rate-limiting).*30/)).toBeInTheDocument();
    expect(screen.queryByText(/Ninguna fuente|No streaming source/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Reintentar|Retry/ }));
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));
  });

  it("dice por qué saltó la fuente anterior (sin pares) hasta que la nueva carga", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 2)));
    vi.mocked(api.addonPlay).mockImplementation((key) =>
      key === "a"
        ? Promise.reject(new ApiError(502, { error: { code: "SOURCE_FAILED", message: "torrentstream: sin pares: no llega nada del fichero" } }))
        : Promise.resolve({ mode: "direct", url: `/s/${key}` }),
    );
    renderPlayer();
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b"));
    expect(screen.getByText(/no tenía pares|had no peers/)).toBeInTheDocument();
    fireEvent(screen.getByTestId("online-video"), new Event("loadeddata"));
    await waitFor(() => expect(screen.queryByText(/no tenía pares|had no peers/)).toBeNull());
  });

  it("sin fuentes lo dice en vez de quedarse cargando", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([]));
    renderPlayer();
    expect(await screen.findByText(/Ninguna fuente de streaming|No streaming source/)).toBeInTheDocument();
  });

  it("con hls.js lo usa aunque el navegador sepa HLS nativo, empieza en 0 y reintenta un error de medio", async () => {
    // Chrome reciente dice que sabe HLS; su reproductor nativo cortaba la
    // película a los pocos segundos con la lista que va creciendo.
    vi.spyOn(HTMLMediaElement.prototype, "canPlayType").mockReturnValue("maybe");
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 2)));
    vi.mocked(api.addonPlay).mockImplementation((key) =>
      Promise.resolve(key === "a" ? { mode: "hls", url: "/h/a.m3u8" } : { mode: "direct", url: "/s/b" }),
    );
    renderPlayer();

    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    const h = hlsMock.instances[0] as unknown as {
      config: { startPosition: number };
      loadSource: ReturnType<typeof vi.fn>;
      recoverMediaError: ReturnType<typeof vi.fn>;
      emit: (d: unknown) => void;
    };
    expect(h.loadSource).toHaveBeenCalledWith("/h/a.m3u8");
    expect(h.config.startPosition).toBe(0);
    expect(screen.getByTestId("online-video")).not.toHaveAttribute("src");

    // Primer error de medio: se reengancha, no se cambia de fuente.
    act(() => h.emit({ fatal: true, type: "mediaError" }));
    expect(h.recoverMediaError).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/1 (de|of) 2/)).toBeInTheDocument();

    // Si vuelve a fallar, ya sí: la siguiente.
    act(() => h.emit({ fatal: true, type: "mediaError" }));
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b"));
  });

  it("lleva los controles del reproductor local, no los del navegador", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "direct", url: "/s/a" });
    renderPlayer();
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));
    expect(screen.getByTestId("online-video")).not.toHaveAttribute("controls");
    const playBtn = screen.getByRole("button", { name: /^(reproducir|play)$/i });
    const play = vi.mocked(HTMLMediaElement.prototype.play);
    play.mockClear();
    fireEvent.click(playBtn);
    expect(play).toHaveBeenCalled();
  });

  it("pide el audio en el idioma de la app y deja cambiar de pista donde iba", async () => {
    await i18n.changeLanguage("es");
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockImplementation((_key, opts) =>
      Promise.resolve({
        mode: "hls",
        url: opts?.audio === 0 ? "/h/a0.m3u8" : "/h/a.m3u8",
        audio: [
          { index: 0, language: "hin", codec: "ac3", channels: 6 },
          { index: 1, language: "spa", codec: "aac", channels: 2 },
        ],
        audio_index: opts?.audio ?? 1,
      }),
    );
    renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    expect(vi.mocked(api.addonPlay).mock.calls[0][1]).toEqual({ lang: expect.stringMatching(/^es/) });

    fireEvent.click(screen.getByRole("button", { name: /^audio$/i }));
    fireEvent.click(screen.getByText(/Español/));
    expect(api.addonPlay).toHaveBeenCalledTimes(1); // ya es la que suena

    const video = screen.getByTestId("online-video") as HTMLVideoElement;
    video.currentTime = 42;
    fireEvent.click(screen.getByRole("button", { name: /^audio$/i }));
    fireEvent.click(screen.getByText(/Hindi/));
    await waitFor(() => expect(hlsMock.instances).toHaveLength(2));
    // Otra pista es otra conversión, que empieza donde iba.
    expect(vi.mocked(api.addonPlay).mock.calls[1][1]).toEqual({ audio: 0, lang: expect.stringMatching(/^es/), start: 42, why: "audio" });
  });

  it("la barra va en tiempo de la película y un salto a lo no convertido pide otra conversión desde ahí", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockImplementation((_key, opts) =>
      Promise.resolve({ mode: "hls", url: `/h/${opts?.start ?? 0}.m3u8`, duration: 8000, start: opts?.start ? opts.start - 2 : undefined }),
    );
    renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    const video = screen.getByTestId("online-video") as HTMLVideoElement;
    // Convertidos 300 s de los 8000.
    Object.defineProperty(video, "duration", { configurable: true, value: 300 });
    fireEvent(video, new Event("timeupdate"));
    expect(screen.getByText("2:13:20")).toBeInTheDocument(); // la duración total

    // +10 s dentro de lo convertido: se mueve el vídeo, sin pedir nada.
    video.currentTime = 100;
    fireEvent.click(screen.getByRole("button", { name: /forward 10|adelantar 10/i }));
    expect(video.currentTime).toBe(110);
    expect(api.addonPlay).toHaveBeenCalledTimes(1);

    // +10 s pasado lo convertido: conversión nueva desde ahí.
    video.currentTime = 295;
    fireEvent.click(screen.getByRole("button", { name: /forward 10|adelantar 10/i }));
    await waitFor(() => expect(hlsMock.instances).toHaveLength(2));
    expect(vi.mocked(api.addonPlay).mock.calls[1][1]).toEqual({ lang: expect.any(String), start: 305, why: "salto" });

    // El vídeo nuevo empieza en 303 (keyframe): su segundo 10 es el 313.
    video.currentTime = 10;
    fireEvent(video, new Event("timeupdate"));
    expect(screen.getByText("5:13")).toBeInTheDocument();
  });

  it("en una lista .m3u8 con varias pistas elige la del idioma, y si no hay, inglés", async () => {
    await i18n.changeLanguage("es");
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "hls", url: "/h/a.m3u8" });
    renderPlayer();
    await waitFor(() => expect(hlsMock.instances).toHaveLength(1));
    const h = hlsMock.instances[0] as unknown as { audioTrack: number; parsed: (t: unknown) => void };
    act(() => h.parsed([{ name: "Hindi", lang: "hi" }, { name: "Castellano", lang: "es" }]));
    expect(h.audioTrack).toBe(1);
    act(() => h.parsed([{ name: "Hindi", lang: "hi" }, { name: "Tamil", lang: "ta" }, { name: "English", lang: "en" }]));
    expect(h.audioTrack).toBe(2);
  });

  it("reanuda donde se quedó, prueba antes la misma release, guarda por dónde va y avisa al acabar", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList([
        { ...cands[0], binge_group: "otra" },
        { ...cands[1], binge_group: "torrentio|1080p|Castellano" },
      ]));
    vi.mocked(api.addonPlay).mockImplementation((key) => Promise.resolve({ mode: "direct", url: `/s/${key}` }));
    const onEnded = vi.fn();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <OnlinePlayer
            type="series"
            id="tt9:1:2"
            title="Serie · T1 · E2"
            onClose={() => {}}
            startAt={600}
            preferBinge="torrentio|1080p|Castellano"
            progress={{ type: "series", title_id: "tt9", episode_id: "tt9:1:2", title: "Serie" }}
            onEnded={onEnded}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    // La de la misma release primero, desde el segundo 600.
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/b"));
    expect(vi.mocked(api.addonPlay).mock.calls[0]).toEqual(["b", expect.objectContaining({ start: 600 }), undefined]);

    const video = screen.getByTestId("online-video") as HTMLVideoElement;
    Object.defineProperty(video, "currentTime", { configurable: true, value: 30 });
    Object.defineProperty(video, "duration", { configurable: true, value: 2400 });
    fireEvent(video, new Event("pause"));
    expect(api.putOnlineProgress).toHaveBeenCalledWith(
      expect.objectContaining({ title_id: "tt9", episode_id: "tt9:1:2", position: 30, duration: 2400, binge_group: "torrentio|1080p|Castellano" }),
      false,
    );
    fireEvent(video, new Event("ended"));
    expect(onEnded).toHaveBeenCalledWith("torrentio|1080p|Castellano");
  });

  it("al cerrar guarda dónde iba, antes de soltar el vídeo", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue(streamList(cands.slice(0, 1)));
    vi.mocked(api.addonPlay).mockResolvedValue({ mode: "direct", url: "/s/a" });
    let position = 95;
    // Como el navegador: load() deja la posición en 0 al momento, sin "pause".
    vi.mocked(HTMLMediaElement.prototype.load).mockImplementation(() => {
      position = 0;
    });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { unmount } = render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <OnlinePlayer
            type="movie"
            id="tt1"
            title="Peli"
            onClose={() => {}}
            progress={{ type: "movie", title_id: "tt1", episode_id: "", title: "Peli" }}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    await waitFor(() => expect(screen.getByTestId("online-video")).toHaveAttribute("src", "/s/a"));
    Object.defineProperty(screen.getByTestId("online-video"), "currentTime", { configurable: true, get: () => position });
    unmount();
    expect(api.putOnlineProgress).toHaveBeenCalledWith(expect.objectContaining({ title_id: "tt1", position: 95 }), true);
  });
});
