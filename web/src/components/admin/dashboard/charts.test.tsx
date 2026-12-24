import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { describe, expect, it } from "vitest";
import { PercentTimeline } from "./PercentTimeline";
import { smoothPath } from "./smoothPath";
import { WeekPanels } from "./WeekPanels";

describe("WeekPanels", () => {
  const serie = { id: "s", type: "series" as const, title: "Serie", minutes: 60 };
  const week = [
    { date: "2026-12-21", watch_minutes: 60, session_count: 2, items: [serie] },
    { date: "2026-12-22", watch_minutes: 0, session_count: 0, items: [] },
    {
      date: "2026-12-23",
      watch_minutes: 210,
      session_count: 3,
      items: [
        { id: "p", type: "movie" as const, title: "Peli", minutes: 120, poster_url: "/api/v1/images/file/p" },
        { ...serie, minutes: 90 },
      ],
    },
  ];
  const titles = () => screen.queryAllByRole("link").map((a) => a.textContent);

  it("suma la semana y, al señalar un día, habla solo de ese día", () => {
    render(<MemoryRouter><WeekPanels week={week} /></MemoryRouter>);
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

  it("sin nada visto en la semana no divide por cero", () => {
    const { container } = render(
      <MemoryRouter>
        <WeekPanels week={week.map((d) => ({ ...d, watch_minutes: 0, items: [] }))} />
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
