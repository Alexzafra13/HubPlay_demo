// HubPlay TV: al entrar se arranca lo que echan desde el segundo que
// toca, sin guardar progreso; en el hueco antes de un programa en punto,
// la continuidad; al acabar, se vuelve a sintonizar.

import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor, act, fireEvent } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import i18n from "@/i18n";

const apiMock = vi.hoisted(() => ({
  getHubTVNow: vi.fn(),
  getHubTVPremieres: vi.fn().mockResolvedValue([]),
  getMyPreferences: vi.fn().mockResolvedValue({}),
}));
vi.mock("@/api/client", () => ({ api: apiMock }));
vi.mock("@/pages/itemDetail/usePlayback", () => ({
  resolveAudioStreamIndex: vi.fn().mockResolvedValue(1),
  resolvePlayerSource: vi.fn().mockResolvedValue({
    playbackMethod: "direct_play", masterPlaylistUrl: null, directUrl: "/api/v1/stream/m1/direct", audioStreamIndex: 1, burnSubtitleIndex: -1,
  }),
}));
const playerProps = vi.hoisted(() => ({ last: null as Record<string, unknown> | null }));
vi.mock("./TVScreen", () => ({
  TVScreen: (props: Record<string, unknown>) => {
    playerProps.last = props;
    return <div data-testid="player" />;
  },
}));

const tunes: string[] = [];
vi.stubGlobal("Audio", class {
  constructor(src: string) { tunes.push(src); }
  play = () => Promise.resolve();
  pause = () => {};
});

// El vídeo "ya se ve": lo que haría el <video> al empezar.
async function startPlaying() {
  await act(async () => (playerProps.last?.onPlaying as () => void)());
}

import { HubTVPlayer } from "./HubTVPlayer";

const channel = { id: "c1", name: "HubPlay Cine", number: 1, color: "#e50914" };
const movie = { start: "2027-03-10T21:00:00Z", end: "2027-03-10T23:00:00Z", kind: "movie" as const, item_id: "m1", title: "Origen", logo_url: "/img/logo" };

function renderPlayer(props: Partial<React.ComponentProps<typeof HubTVPlayer>> = {}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <HubTVPlayer channel={channel} onClose={vi.fn()} {...props} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeEach(async () => {
  await i18n.changeLanguage("es");
  apiMock.getHubTVNow.mockReset();
  playerProps.last = null;
});

describe("HubTVPlayer", () => {
  it("arranca a mitad, como la tele: solo el logo de HubPlay TV, sin rotular lo que se ve", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 1800 });
    renderPlayer();
    await screen.findByTestId("player");
    await startPlaying();
    expect((playerProps.last?.slot as { item_id: string }).item_id).toBe("m1");
    expect(playerProps.last?.startPosition as number).toBeGreaterThanOrEqual(1800);
    expect(screen.getByAltText("HubPlay TV")).toBeInTheDocument();
    expect(screen.queryByText("Ahora")).toBeNull();
    expect(screen.queryByAltText("Origen")).toBeNull();
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("anuncia la película que viene al final, con su logo y la hora", async () => {
    const soon = new Date(Date.now() + 60_000).toISOString();
    apiMock.getHubTVNow.mockResolvedValue({
      now: { ...movie, start: new Date(Date.now() - 3_600_000).toISOString(), end: soon },
      offset_s: 3540,
      next: { ...movie, item_id: "m2", title: "Interstellar", logo_url: "/img/inter", start: soon },
    });
    renderPlayer();
    await screen.findByTestId("player");
    await startPlaying();
    // El rótulo de lo siguiente sale pasados los primeros segundos.
    await waitFor(() => expect(screen.getByAltText("Interstellar")).toBeInTheDocument(), { timeout: 12_000 });
    expect(screen.getByText("A continuación")).toBeInTheDocument();
  }, 15_000);

  it("cortinilla del canal hasta que el vídeo se ve, con lo que empieza", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    renderPlayer();
    await screen.findByTestId("player");
    expect(screen.getByRole("status", { name: "HubPlay Cine" })).toBeInTheDocument();
    expect(screen.getByText("Origen")).toBeInTheDocument();
    await startPlaying();
    // Dura al menos 2,5 s aunque el vídeo ya se vea.
    await waitFor(() => expect(screen.queryByRole("status", { name: "HubPlay Cine" })).toBeNull(), { timeout: 5_000 });
  }, 8_000);

  it("tocar saca el botón de cerrar (también durante la cortinilla) y se esconde solo", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    const onClose = vi.fn();
    renderPlayer({ onClose });
    await screen.findByTestId("player");
    expect(screen.getByRole("status", { name: "HubPlay Cine" })).toBeInTheDocument();
    const close = screen.getByRole("button", { name: "Cerrar" });
    expect(playerProps.last?.chrome).toBe(true);
    await waitFor(() => expect(playerProps.last?.chrome).toBe(false), { timeout: 4_000 });
    fireEvent.click(screen.getByTestId("player"));
    expect(playerProps.last?.chrome).toBe(true);
    fireEvent.click(close);
    expect(onClose).toHaveBeenCalledTimes(1);
  }, 8_000);

  it("cambiar de canal no desmonta el marco (se mantiene la pantalla completa)", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    const client = new QueryClient();
    const ui = (c: typeof channel) => (
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <HubTVPlayer channel={c} onClose={vi.fn()} />
        </MemoryRouter>
      </QueryClientProvider>
    );
    const { container, rerender } = render(ui(channel));
    await screen.findByTestId("player");
    const box = container.firstElementChild;
    rerender(ui({ ...channel, id: "c2", name: "HubPlay Series" }));
    expect(container.firstElementChild).toBe(box);
    expect(screen.getByRole("status", { name: "HubPlay Series" })).toBeInTheDocument();
  });

  it("zapping: ↓ pasa al siguiente canal de HubPlay TV", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    const other = { id: "c2", name: "HubPlay Series", number: 2, color: "#0dbfff" };
    const onSwitch = vi.fn();
    renderPlayer({ channels: [channel, other], onSwitch });
    await screen.findByTestId("player");
    fireEvent.keyDown(window, { key: "ArrowDown" });
    expect(onSwitch).toHaveBeenCalledWith(other);
    fireEvent.keyDown(window, { key: "ArrowUp" });
    expect(onSwitch).toHaveBeenLastCalledWith(other);
  });

  it("con el canal abierto la página no hace scroll (sin barra al lado en el móvil)", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    const { unmount } = renderPlayer();
    await screen.findByTestId("player");
    expect(document.body.style.overflow).toBe("hidden");
    unmount();
    expect(document.body.style.overflow).toBe("");
  });

  it("al acabar vuelve a sintonizar lo siguiente", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    renderPlayer();
    await screen.findByTestId("player");
    apiMock.getHubTVNow.mockResolvedValue({ now: { ...movie, item_id: "m2", start: movie.end, end: "2027-03-11T01:00:00Z" }, offset_s: 0 });
    await act(async () => (playerProps.last?.onEnded as () => void)());
    await waitFor(() => expect((playerProps.last?.slot as { item_id: string }).item_id).toBe("m2"));
  });

  it("en el hueco, la continuidad con lo que viene", async () => {
    apiMock.getHubTVNow.mockResolvedValue({
      now: { start: "2027-03-10T21:50:00Z", end: "2099-01-01T22:00:00Z", kind: "filler" },
      offset_s: 60,
      next: { ...movie, start: "2027-03-10T22:00:00Z" },
    });
    renderPlayer();
    expect(await screen.findByText("A continuación")).toBeInTheDocument();
    expect(screen.getByAltText("Origen")).toHaveAttribute("src", "/img/logo");
    expect(screen.queryByTestId("player")).toBeNull();
  });

  it("una cita se presenta en los últimos segundos del hueco con la sintonía, hasta que se ve la película", async () => {
    tunes.length = 0;
    const start = new Date(Date.now() + 9_400).toISOString();
    const night = { ...movie, start, end: "2099-01-01T00:00:00Z", session: "prime" };
    apiMock.getHubTVNow.mockResolvedValue({ now: { start: new Date(Date.now() - 60_000).toISOString(), end: start, kind: "filler" }, offset_s: 60, next: night });
    renderPlayer();
    await waitFor(() => expect(screen.getByText("Cine de noche")).toBeInTheDocument(), { timeout: 2_000 });
    expect(tunes).toEqual(["/hubtv/ident.mp3"]);
    const ident = screen.getByRole("status", { name: "HubPlay Cine" });
    apiMock.getHubTVNow.mockResolvedValue({ now: night, offset_s: 0 });
    await screen.findByTestId("player", {}, { timeout: 11_000 });
    // La misma cortinilla, sin volver a empezar ni sonar otra vez.
    expect(screen.getByRole("status", { name: "HubPlay Cine" })).toBe(ident);
    expect(tunes).toHaveLength(1);
    await startPlaying();
    expect(screen.queryByRole("status", { name: "HubPlay Cine" })).toBeNull();
  }, 15_000);

  it("la sintonía corta suena entre programas, no al entrar, y silenciado no", async () => {
    tunes.length = 0;
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    renderPlayer();
    await screen.findByTestId("player");
    expect(tunes).toEqual([]);
    apiMock.getHubTVNow.mockResolvedValue({ now: { ...movie, item_id: "m2", start: movie.end, end: "2027-03-11T01:00:00Z" }, offset_s: 0 });
    await act(async () => (playerProps.last?.onEnded as () => void)());
    expect(tunes).toEqual(["/hubtv/ident-short.mp3"]);
    await screen.findByTestId("player");
    act(() => (playerProps.last?.onMuted as (m: boolean) => void)(true));
    await act(async () => (playerProps.last?.onEnded as () => void)());
    expect(tunes).toHaveLength(1);
    await waitFor(() => expect(playerProps.last?.muted).toBe(true));
  });

  it("con el reloj del PC adelantado el hueco dura lo que toca (no entra en bucle)", async () => {
    // El hueco de 10 min empezó hace 1, pero este reloj va 30 min por delante.
    const start = Date.now() - 31 * 60_000;
    apiMock.getHubTVNow.mockResolvedValue({
      now: { start: new Date(start).toISOString(), end: new Date(start + 600_000).toISOString(), kind: "filler" },
      offset_s: 60,
      next: movie,
    });
    renderPlayer();
    await screen.findByText("A continuación");
    await new Promise((r) => setTimeout(r, 1_500));
    expect(apiMock.getHubTVNow).toHaveBeenCalledTimes(1);
  });

  it("sin señal lo dice y vuelve sola", async () => {
    apiMock.getHubTVNow.mockRejectedValueOnce(new Error("red"));
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10 });
    renderPlayer();
    expect(await screen.findByText("Sin señal. Volviendo a conectar…")).toBeInTheDocument();
    expect(await screen.findByTestId("player", {}, { timeout: 4_000 })).toBeInTheDocument();
  }, 8_000);

  it("un programa que falla tres veces seguidas deja paso a la continuidad", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 10, next: { ...movie, item_id: "m2", title: "Interstellar", logo_url: "/img/inter" } });
    renderPlayer();
    for (let i = 0; i < 3; i++) {
      await screen.findByTestId("player");
      act(() => (playerProps.last?.onError as () => void)());
      if (i < 2) fireEvent.click(await screen.findByRole("button", { name: "Reintentar" }));
    }
    expect(await screen.findByAltText("Interstellar")).toBeInTheDocument();
    expect(screen.queryByTestId("player")).toBeNull();
  });

  it("un fichero más corto que su franja espera a lo siguiente en vez de repetir su final", async () => {
    apiMock.getHubTVNow.mockResolvedValue({ now: movie, offset_s: 7190, next: { ...movie, item_id: "m2", title: "Interstellar", logo_url: "/img/inter", start: movie.end } });
    renderPlayer();
    await screen.findByTestId("player");
    await act(async () => (playerProps.last?.onEnded as () => void)());
    expect(await screen.findByAltText("Interstellar")).toBeInTheDocument();
    expect(screen.queryByTestId("player")).toBeNull();
  });
});
