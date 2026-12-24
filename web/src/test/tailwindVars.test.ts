// En Tailwind v4 una variable va entre paréntesis: `rounded-(--radius-md)`.
// Con corchetes (`rounded-[--radius-md]`, sintaxis de v3) sale
// `border-radius: --radius-md`, que no vale, y toda la app tenía los
// botones y campos cuadrados sin que nada fallara.
import { describe, it, expect } from "vitest";

const sources = import.meta.glob(["../**/*.{ts,tsx}", "!../**/*.test.{ts,tsx}"], {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;

describe("clases de Tailwind con variables CSS", () => {
  it("usan paréntesis y no corchetes", () => {
    const bad = Object.entries(sources).flatMap(([file, text]) =>
      (text.match(/[\w-]+-\[--[\w-]+\]/g) ?? []).map((m) => `${file}: ${m}`),
    );
    expect(bad).toEqual([]);
  });

  // min-h-screen es 100vh: en el móvil sobra la barra del navegador y el
  // login se desplazaba sin tener nada debajo. Va min-h-viewport.
  it("no usan min-h-screen", () => {
    const bad = Object.keys(sources).filter((file) => /\bmin-h-screen\b/.test(sources[file]));
    expect(bad).toEqual([]);
  });

  // Ampliar la imagen dentro de su marco le corta los bordes: al pasar el
  // ratón crece la tarjeta entera (card-lift).
  it("no amplían una carátula dentro de su marco", () => {
    const bad = Object.keys(sources).filter((file) => /object-cover[^"`]*group-hover:scale-/.test(sources[file]));
    expect(bad).toEqual([]);
  });

  it("no le ponen un borde de color al pasar el ratón", () => {
    const bad = Object.keys(sources).filter((file) => /card-lift[^"`]*group-hover:(ring|border)-/.test(sources[file]));
    expect(bad).toEqual([]);
  });
});
