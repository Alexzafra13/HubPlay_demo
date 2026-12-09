import { describe, it, expect, beforeAll, afterAll } from "vitest";
import { dayWindowStart, hourTicks } from "./epgHelpers";

// El día del cambio de hora dura 25 h (octubre) o 23 h (marzo): con
// "medianoche + 24 h" y etiquetas 00:00…23:00 fijas, la regla quedaba una
// hora desfasada de los programas y "Mañana" empezaba a las 23:00.
describe("ventana de la guía y cambio de hora (Europe/Madrid)", () => {
  let prevTZ: string | undefined;
  beforeAll(() => {
    prevTZ = process.env.TZ;
    process.env.TZ = "Europe/Madrid";
  });
  afterAll(() => {
    process.env.TZ = prevTZ;
  });

  // 25-10-2026, 10:00: a las 03:00 se vuelve a las 02:00. Función: la
  // zona se fija en beforeAll, después de cargar el módulo.
  const octDay = () => new Date(2026, 9, 25, 10, 0).getTime();

  it("\"Mañana\" desde el día de 25 h empieza a medianoche", () => {
    const start = dayWindowStart(octDay(), 1);
    const d = new Date(start);
    expect([d.getDate(), d.getHours(), d.getMinutes()]).toEqual([26, 0, 0]);
  });

  it("las etiquetas siguen la hora local real", () => {
    const ticks = hourTicks(dayWindowStart(octDay(), 0), 24, octDay());
    expect(ticks.slice(0, 5).map((t) => t.label)).toEqual(["00:00", "01:00", "02:00", "02:00", "03:00"]);
    expect(ticks.find((t) => t.isNow)?.label).toBe("10:00");
  });
});
