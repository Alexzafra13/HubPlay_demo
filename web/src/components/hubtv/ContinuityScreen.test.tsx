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
/** El tráiler en marcha: `seconds` de los `duration` que dura. */
function plays(seconds: number, duration = 120) {
  youtube({ event: "onStateChange", info: 1 });
  for (let t = 0; t <= seconds; t++) {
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

  it("con tráiler: se ve cuando arranca, se le puede dar sonido y al acabar pasa a la siguiente", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)]);
    expect(frame()!.src).toContain("/embed/yt1");
    expect(screen.queryByRole("button")).toBeNull();
    plays(1);
    fireEvent.click(screen.getByRole("button", { name: "Activar sonido" }));
    expect(screen.getByRole("button", { name: "Silenciar" })).toBeInTheDocument();
    // No se corta a los 12 s como una promo sin tráiler.
    plays(60);
    expect(screen.getByText("Origen")).toBeInTheDocument();
    youtube({ event: "infoDelivery", info: { playerState: 0 } });
    expect(screen.getByText("Dune")).toBeInTheDocument();
    // Cada tráiler, una vez: a la vuelta, la imagen.
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Origen")).toBeInTheDocument();
    expect(frame()).toBeNull();
  });

  it("si el tráiler no se puede ver, se queda la promo con su imagen", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)]);
    youtube({ event: "onError", info: 150 }, "https://otra.web");
    expect(frame()).not.toBeNull(); // de otro sitio no se hace caso
    youtube({ event: "onError", info: 150 });
    expect(frame()).toBeNull();
    expect(screen.getByText("Origen")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText("Dune")).toBeInTheDocument();
  });

  it("si no arranca en 8 s (red, bloqueador), también", () => {
    show([promo("Origen", 15, "yt1")]);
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
    plays(1, 150);
    expect(frame()).toBeNull();
    expect(screen.getByText("15:00")).toBeInTheDocument();
    unmount();
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)], 2);
    plays(100, 110);
    expect(frame()).not.toBeNull();
  });

  it("antes de una cita, el tráiler acaba antes de su presentación", () => {
    show([{ ...promo("Origen", 15, "yt1"), session: "afternoon" }], 2);
    plays(1, 115);
    expect(frame()).toBeNull();
  });

  it("se quita justo antes de la pantalla final de YouTube", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)]);
    plays(118, 120);
    expect(frame()).not.toBeNull();
    youtube({ event: "infoDelivery", info: { currentTime: 119.1 } });
    expect(frame()).toBeNull();
    expect(screen.getByText("Dune")).toBeInTheDocument();
  });

  it("un tráiler que se queda colgado no deja la pantalla parada", () => {
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)]);
    plays(20);
    act(() => void vi.advanceTimersByTime(6_000));
    expect(frame()).toBeNull();
    expect(screen.getByText("Dune")).toBeInTheDocument();
  });

  it("como en el cine: lo que viene y, entre medias, tráileres de estrenos", () => {
    const premiere = (title: string, in_theaters: boolean): HubTVPremiere => ({ title, in_theaters, release_date: "2027-04-02", trailer: { site: "YouTube", key: `yt-${title}` } });
    show([promo("Origen", 15, "yt1"), promo("Dune", 18)], 10, [premiere("Estreno", false), premiere("Cartelera", true)]);
    // La que está a punto de empezar, sin su tráiler.
    expect(screen.getByText("Origen")).toBeInTheDocument();
    expect(frame()).toBeNull();
    act(() => void vi.advanceTimersByTime(12_000));
    const titles = ["Estreno", "Cartelera"];
    const first = titles.find((x) => screen.queryByText(x))!;
    expect(frame()!.src).toContain(`/embed/yt-${first}`);
    plays(1);
    expect(screen.getByText(first === "Estreno" ? "2 de abril" : "En cines")).toBeInTheDocument();
    youtube({ event: "onStateChange", info: 0 });
    // El cartel (tercero) y luego la siguiente promo.
    expect(screen.getAllByRole("listitem")).toHaveLength(2);
    act(() => void vi.advanceTimersByTime(14_000));
    expect(screen.getByText("Dune")).toBeInTheDocument();
    act(() => void vi.advanceTimersByTime(12_000));
    expect(screen.getByText(titles.find((x) => x !== first)!)).toBeInTheDocument();
    // Si no se puede ver, a lo siguiente.
    youtube({ event: "onError", info: 150 });
    expect(screen.getByText("Origen")).toBeInTheDocument();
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
