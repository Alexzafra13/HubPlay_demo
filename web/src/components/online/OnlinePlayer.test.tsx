import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";

import "@/i18n";
import { OnlinePlayer, STALL_MS } from "./OnlinePlayer";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({ api: { getOnlineStreams: vi.fn(), addonPlay: vi.fn() } }));

// hls.js de mentira: guarda cada instancia para disparar sus errores.
const hlsMock = vi.hoisted(() => ({ instances: [] as Array<Record<string, unknown>> }));
vi.mock("hls.js", () => {
  class FakeHls {
    static isSupported = () => true;
    static Events = { ERROR: "hlsError" };
    static ErrorTypes = { MEDIA_ERROR: "mediaError", NETWORK_ERROR: "networkError" };
    handlers: Record<string, (e: string, d: unknown) => void> = {};
    loadSource = vi.fn();
    attachMedia = vi.fn();
    recoverMediaError = vi.fn();
    destroy = vi.fn();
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
afterEach(() => vi.useRealTimers());

function renderPlayer() {
  return render(
    <MemoryRouter>
      <OnlinePlayer type="movie" id="tt1" title="Peli" onClose={() => {}} />
    </MemoryRouter>,
  );
}

describe("OnlinePlayer", () => {
  it("si una fuente falla (API o vídeo) pasa a la siguiente y avisa al acabar", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue({ candidates: cands });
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

  it("una fuente que no carga en STALL_MS cuenta como caída", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    vi.mocked(api.getOnlineStreams).mockResolvedValue({ candidates: cands.slice(0, 2) });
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

  it("sin fuentes lo dice en vez de quedarse cargando", async () => {
    vi.mocked(api.getOnlineStreams).mockResolvedValue({ candidates: [] });
    renderPlayer();
    expect(await screen.findByText(/Ninguna fuente de streaming|No streaming source/)).toBeInTheDocument();
  });

  it("con hls.js lo usa aunque el navegador sepa HLS nativo, empieza en 0 y reintenta un error de medio", async () => {
    // Chrome reciente dice que sabe HLS; su reproductor nativo cortaba la
    // película a los pocos segundos con la lista que va creciendo.
    vi.spyOn(HTMLMediaElement.prototype, "canPlayType").mockReturnValue("maybe");
    vi.mocked(api.getOnlineStreams).mockResolvedValue({ candidates: cands.slice(0, 2) });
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
});
