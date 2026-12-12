import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";

import "@/i18n";
import { OnlinePlayer, STALL_MS } from "./OnlinePlayer";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({ api: { getOnlineStreams: vi.fn(), addonPlay: vi.fn() } }));

const cands = ["a", "b", "c"].map((k) => ({ key: k, addon: `Add-on ${k}`, label: `${k}-1080p`, web_ready: true }));

beforeEach(() => {
  vi.clearAllMocks();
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
});
