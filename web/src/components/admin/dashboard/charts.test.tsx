import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { DayBars } from "./DayBars";
import { PercentTimeline } from "./PercentTimeline";
import { smoothPath } from "./smoothPath";

describe("DayBars", () => {
  const days = [
    { key: "a", label: "lun", value: 60, detail: "lunes: 1 h, 2 sesiones" },
    { key: "b", label: "mar", value: 0, detail: "martes: 0 min, 0 sesiones" },
  ];

  it("avisa del día señalado, con ratón o con teclado", () => {
    const onActive = vi.fn();
    render(<DayBars days={days} active={null} onActive={onActive} />);
    fireEvent.focus(screen.getByRole("button", { name: "martes: 0 min, 0 sesiones" }));
    expect(onActive).toHaveBeenLastCalledWith(1);
    fireEvent.pointerEnter(screen.getByRole("button", { name: /lunes/ }));
    expect(onActive).toHaveBeenLastCalledWith(0);
  });

  it("sin nada visto en la semana no divide por cero", () => {
    const { container } = render(
      <DayBars days={days.map((d) => ({ ...d, value: 0 }))} active={null} onActive={vi.fn()} />,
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
