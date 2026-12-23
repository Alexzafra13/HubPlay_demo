import { describe, it, expect } from "vitest";

// Tailwind no avisa de una clase de color que no existe: el texto sale sin
// color. Pasó con `text-danger` y `text-text` en diálogos y formularios.
const css = import.meta.glob("./*.css", { eager: true, query: "?raw", import: "default" });
const sources = import.meta.glob(["../**/*.tsx", "!../**/*.test.tsx"], {
  eager: true,
  query: "?raw",
  import: "default",
});

const OWN = "bg|text|border|danger|error|info|success|warning|accent|live|card|surface|muted|primary|secondary";

describe("clases de color del tema", () => {
  it("todas las que se usan están definidas", () => {
    const defined = new Set(
      Object.values(css).flatMap((s) => [...String(s).matchAll(/--color-([a-z0-9-]+)\s*:/g)].map((m) => m[1])),
    );
    expect(defined.has("text-primary")).toBe(true);

    const re = new RegExp(`(?<![\\w-])(?:bg|text|border|ring|from|via|to)-((?:${OWN})(?:-[a-z0-9-]+)?)(?![\\w-])`, "g");
    const unknown = Object.entries(sources).flatMap(([file, src]) =>
      [...String(src).replace(/^\s*(\/\/|\*).*$/gm, "").matchAll(re)].filter((m) => !defined.has(m[1])).map((m) => `${file}: ${m[0]}`),
    );
    expect(unknown).toEqual([]);
  });
});
