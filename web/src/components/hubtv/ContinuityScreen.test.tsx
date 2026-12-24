// El hueco de HubPlay TV: van pasando promos, con su tráiler si lo hay.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, fireEvent } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import i18n from "@/i18n";
import type { HubTVPremiere, HubTVSlot } from "@/api/types";

vi.mock("@/api/client", () => ({ api: { getMyPreferences: vi.fn().mockResolvedValue({}) } }));

import { ContinuityScreen } from "./ContinuityScreen";

const now = new Date("2027-03-10T14:50:00");
const at = (h: number) => new Date(2027, 2, 10, h).toISOString();
const promo = (id: string, h: number, trailer?: string): HubTVSlot => ({
  start: at(h), end: at(h + 2), kind: "movie", item_id: id, title: id, ...(trailer ? { trailer: { site: "YouTube", key: trailer } } : {}),
});

function show(promos: HubTVSlot[], minutes = 10, premieres: HubTVPremiere[] = []) {
  const filler: HubTVSlot = { start: now.toISOString(), end: new Date(now.getTime() + minutes * 60_000).toISOString(), kind: "filler" };
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <ContinuityScreen channelName="HubPlay Cine" filler={filler} skew={0} promos={promos} premieres={premieres} chrome={false} />
    </QueryClientProvider>,
  );
}

const frame = () => document.querySelector("iframe");
/** Lo que diría el reproductor de YouTube. */
function youtube(msg: object, origin = "https://www.youtube-nocookie.com") {
  act(() => {
    window.dispatchEvent(new MessageEvent("message", { data: JSON.stringify(msg), origin, source: frame()!.contentWindow }));
  });
}
/** El tráiler en marcha desde `from` hasta `seconds` de los `duration` que
 *  dura. Se enseña a los 3 s, sin botones encima. */
function plays(seconds: number, duration = 120, from = 0) {
  youtube({ event: "onStateChange", info: 1 });
  for (let t = from; t <= seconds; t++) {
    youtube({ event: "infoDelivery", info: { currentTime: t + 0.2, progressState: { duration } } });
    if (!frame()) return;
    act(() => void vi.advanceTimersByTime(1_000));
  }
}

beforeEach(async () => {
  await i18n.changeLanguage("es");
  vi.useFakeTimers({ now });
});
afterEach(() => vi.useRealTimers());

describe("ContinuityScreen", () => {
  it("sin tráiler van pasando: lo que viene, más tarde, el cartel, esta noche, y vuelta a empezar", () => {
    show([promo("Origen", 15), promo("Dune", 18), promo("Alien", 22)]);
    expect(screen.getByText("A continuación")).toBeInTheDocument();
    expect(screen.getByText("Origen")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Más tarde")).toBeInTheDocument();
    expect(screen.getByText("Dune")).toBeInTheDocument();
    // El cartel con las que vienen (solo una es de noche).
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("A continuación en HubPlay Cine")).toBeInTheDocument();
    expect(screen.getAllByRole("listitem").map((x) => x.textContent)).toEqual(["Origen15:00", "Dune18:00", "Alien22:00"]);
    act(() => void vi.advanceTimersByTime(14_000));
    expect(screen.getByText("Esta noche")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Origen")).toBeInTheDocument();
  });

  it("una pausa corta es el tráiler de lo que viene, con sonido si se pide; luego, las imágenes", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)], 3);
    expect(frame()!.src).toContain("/embed/yt1");
    expect(screen.queryByRole("button")).toBeNull();
    plays(4);
    fireEvent.click(screen.getByRole("button", { name: "Activar sonido" }));
    expect(screen.getByRole("button", { name: "Silenciar" })).toBeInTheDocument();
    // No se corta a los 12 s como una promo sin tráiler.
    plays(60, 120, 5);
    expect(screen.getByText("Origen")).toBeInTheDocument();
    youtube({ event: "infoDelivery", info: { playerState: 0 } });
    // Cada tráiler, una vez.
    expect(frame()).toBeNull();
    expect(screen.getByText("Origen")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Dune")).toBeInTheDocument();
    expect(frame()).toBeNull();
  });

  it("si el tráiler no se puede ver, se queda la promo con su imagen", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)], 3);
    youtube({ event: "onError", info: 150 }, "https://otra.web");
    expect(frame()).not.toBeNull(); // de otro sitio no se hace caso
    youtube({ event: "onError", info: 150 });
    expect(frame()).toBeNull();
    expect(screen.getByText("Origen")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Dune")).toBeInTheDocument();
  });

  it("si no arranca en 8 s (red, bloqueador), también", () => {
    show([promo("Origen", 15, "yt1")], 3);
    expect(frame()).not.toBeNull();
    act(() => void vi.advanceTimersByTime(8_000));
    expect(frame()).toBeNull();
    expect(screen.getByText("Origen")).toBeInTheDocument();
  });

  it("quedando menos de 90 s no empieza un tráiler", () => {
    show([promo("Origen", 15, "yt1")], 1.4);
    expect(frame()).toBeNull();
  });

  it("solo se ve un tráiler que cabe entero: si no, la imagen", () => {
    const { unmount } = show([promo("Origen", 15, "yt1")], 2);
    plays(4, 150);
    expect(frame()).toBeNull();
    expect(screen.getByText("15:00")).toBeInTheDocument();
    unmount();
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)], 2);
    plays(100, 110);
    expect(frame()).not.toBeNull();
  });

  it("antes de una cita, el tráiler acaba antes de su presentación", () => {
    show([{ ...promo("Origen", 15, "yt1"), session: "afternoon" }], 2);
    plays(4, 115);
    expect(frame()).toBeNull();
  });

  it("se quita justo antes de la pantalla final de YouTube", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)], 3);
    plays(118, 120);
    expect(frame()).not.toBeNull();
    youtube({ event: "infoDelivery", info: { currentTime: 119.1 } });
    expect(frame()).toBeNull();
    expect(screen.getByText("15:00")).toBeInTheDocument();
  });

  it("un tráiler que se queda colgado no deja la pantalla parada", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)], 3);
    plays(20);
    act(() => void vi.advanceTimersByTime(6_000));
    expect(frame()).toBeNull();
    expect(screen.getByText("15:00")).toBeInTheDocument();
  });

  const premiere = (title: string, in_theaters = false): HubTVPremiere => ({ title, in_theaters, release_date: "2027-04-02", trailer: { site: "YouTube", key: `yt-${title}` } });

  it("como en el cine: los estrenos y, al final, el tráiler de la que empieza", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)], 8, [premiere("Estreno"), premiere("Cartelera", true), premiere("Verano")]);
    // Primero se anuncia sin su tráiler.
    expect(screen.getByText("Origen")).toBeInTheDocument();
    expect(frame()).toBeNull();
    act(() => void vi.advanceTimersByTime(12_000));
    const seen: string[] = [];
    while (frame()) {
      seen.push(frame()!.src.match(/embed\/([^?]+)/)![1]);
      plays(4);
      if (seen.at(-1) === "yt-Estreno") expect(screen.getByText("2 de abril")).toBeInTheDocument();
      if (seen.at(-1) === "yt-Cartelera") expect(screen.getByText("En cines")).toBeInTheDocument();
      plays(140, 140, 5);
      if (seen.length === 2 && !frame()) act(() => void vi.advanceTimersByTime(14_000)); // el cartel
    }
    expect(seen).toHaveLength(3);
    expect(new Set(seen.slice(0, 2)).size).toBe(2);
    expect(seen[2]).toBe("yt1");
    expect(screen.getByText("15:00")).toBeInTheDocument();
  });

  it("un estreno que no dejaría sitio al tráiler de la que empieza no se ve", () => {
    show([promo("Origen", 15, "yt1")], 5, [premiere("Largo")]);
    act(() => void vi.advanceTimersByTime(12_000));
    expect(frame()!.src).toContain("yt-Largo");
    plays(4, 145);
    expect(frame()).toBeNull();
    for (let i = 0; i < 6 && !frame(); i++) act(() => void vi.advanceTimersByTime(12_000));
    expect(frame()!.src).toContain("/embed/yt1");
  });

  it("si la que empieza no tiene tráiler, los estrenos llegan hasta el final", () => {
    show([promo("Origen", 15)], 3, [premiere("Estreno")]);
    act(() => void vi.advanceTimersByTime(12_000));
    expect(frame()!.src).toContain("yt-Estreno");
  });

  it("sin tiempo para un estreno, lo que viene", () => {
    show([promo("Origen", 15)], 1, [{ title: "Estreno", in_theaters: true, release_date: "2027-03-01", trailer: { site: "YouTube", key: "x" } }]);
    act(() => void vi.advanceTimersByTime(12_000));
    expect(frame()).toBeNull();
    expect(screen.getByText("Origen")).toBeInTheDocument();
  });

  it("con dos o más películas de noche: Esta noche en el canal, con el nombre de la cita", () => {
    show([promo("Origen", 18), promo("Dune", 20), { ...promo("Alien", 22), session: "prime" }]);
    act(() => void vi.advanceTimersByTime(24_000));
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Esta noche en HubPlay Cine")).toBeInTheDocument();
    expect(screen.getAllByRole("listitem").map((x) => x.textContent)).toEqual(["Dune20:00", "Cine de nocheAlien22:00"]);
  });
});
