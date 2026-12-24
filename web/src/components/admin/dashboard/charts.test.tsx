import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { describe, expect, it } from "vitest";
import "@/i18n";
import { PercentTimeline } from "./PercentTimeline";
import { smoothPath } from "./smoothPath";
import { WeekPanels } from "./WeekPanels";

describe("WeekPanels", () => {
  const serie = { id: "s", type: "series" as const, title: "Serie", minutes: 60, user_ids: ["ana"] };
  const ana = { id: "ana", username: "ana", display_name: "Ana" };
  const luis = { id: "luis", username: "luis", display_name: "Luis" };
  const week = [
    { date: "2026-12-21", watch_minutes: 60, session_count: 2, items: [serie] },
    { date: "2026-12-22", watch_minutes: 0, session_count: 0, items: [] },
    {
      date: "2026-12-23",
      watch_minutes: 210,
      session_count: 3,
      items: [
        { id: "p", type: "movie" as const, title: "Peli", minutes: 120, poster_url: "/api/v1/images/file/p", user_ids: ["ana"] },
        { ...serie, minutes: 90, user_ids: ["ana", "luis"] },
      ],
    },
  ];
  const titles = () => screen.queryAllByRole("link").map((a) => a.textContent);

  it("suma la semana y, al señalar un día, habla solo de ese día", () => {
    render(<MemoryRouter><WeekPanels week={week} people={[]} /></MemoryRouter>);
    expect(titles()).toHaveLength(2);
    expect(titles()[0]).toContain("Serie"); // 60 + 90 gana a 120

    const [, tuesday, wednesday] = screen.getAllByRole("button");
    fireEvent.focus(wednesday);
    expect(titles()[0]).toContain("Peli");
    fireEvent.focus(tuesday);
    expect(titles()).toHaveLength(0);
    fireEvent.blur(tuesday);
    expect(titles()).toHaveLength(2);
  });

  it("dice quién ha visto cada cosa, sin repetir, solo si ven cosas varios", () => {
    const { rerender } = render(<MemoryRouter><WeekPanels week={week} people={[ana, luis]} /></MemoryRouter>);
    const names = () => screen.queryAllByRole("img").map((v) => v.getAttribute("title"));
    expect(names()).toEqual(["Ana, Luis", "Ana"]);
    rerender(<MemoryRouter><WeekPanels week={week} people={[ana]} /></MemoryRouter>);
    expect(names()).toEqual([]);
  });

  it("un canal sale sin enlace: no tiene ficha", () => {
    const channel = { id: "channel:La 1", type: "channel" as const, title: "La 1", minutes: 40, user_ids: ["ana"] };
    render(
      <MemoryRouter>
        <WeekPanels week={[{ date: "2026-12-23", watch_minutes: 40, session_count: 0, items: [channel] }]} people={[ana]} />
      </MemoryRouter>,
    );
    expect(screen.getByText("La 1")).toBeInTheDocument();
    // Sin canales la cabecera decía "0 vídeos" con 40 minutos vistos.
    expect(screen.getByText("1 channel")).toBeInTheDocument();
    expect(titles()).toEqual([]);
  });

  it("sin nada visto en la semana no divide por cero", () => {
    const { container } = render(
      <MemoryRouter>
        <WeekPanels week={week.map((d) => ({ ...d, watch_minutes: 0, items: [] }))} people={[]} />
      </MemoryRouter>,
    );
    expect(container.innerHTML).not.toContain("NaN");
  });
});

describe("PercentTimeline", () => {
  const samples = [10, 80, 30].map((value, i) => ({ ts: i * 30_000, value }));

  it("los textos del eje salen enteros y arranca en la última muestra", () => {
    render(<PercentTimeline samples={samples} label="CPU" />);
    expect(screen.getByText("100%")).toBeInTheDocument();
    expect(screen.getByRole("slider", { name: "CPU" })).toHaveAttribute("aria-valuenow", "30");
  });

  it("se recorre con las flechas", () => {
    render(<PercentTimeline samples={samples} label="CPU" />);
    fireEvent.keyDown(screen.getByRole("slider"), { key: "ArrowLeft" });
    expect(screen.getByText("80.0%")).toBeInTheDocument();
  });
});

describe("smoothPath", () => {
  it("la curva no se sale de lo medido", () => {
    const path = smoothPath([[0, 90], [10, 90], [20, 20], [30, 25], [40, 25]]);
    const ys = [...path.matchAll(/,(-?[\d.]+)/g)].map((m) => Number(m[1]));
    expect(Math.min(...ys)).toBe(20);
    expect(Math.max(...ys)).toBe(90);
  });
});
