import { describe, it, expect } from "vitest";
import en from "./locales/en.json";
import es from "./locales/es.json";

// Una clave que falta no falla: sale la clave tal cual o el `defaultValue` en
// español también con la interfaz en inglés. Llegó a haber 157.
const sources = import.meta.glob(["../**/*.{ts,tsx}", "!../**/*.test.{ts,tsx}"], {
  eager: true,
  query: "?raw",
  import: "default",
});

interface Tree {
  [key: string]: string | Tree;
}

function flatten(node: Tree, prefix = ""): string[] {
  return Object.entries(node).flatMap(([k, v]) =>
    typeof v === "string" ? [prefix + k] : flatten(v, `${prefix}${k}.`),
  );
}

// Dentro de t(…), i18nKey, una tabla con `key`, o cualquier "admin.…" suelto
// (los que van en un ternario).
const USED = /(?:\bt\(\s*|i18nKey=|[kK]ey:\s*|(?=["'`]admin\.))["'`]([a-zA-Z]\w*(?:\.[\w-]+)+)["'`]/g;

describe("textos traducidos", () => {
  it("los dos idiomas tienen las mismas claves", () => {
    expect(flatten(en).sort()).toEqual(flatten(es).sort());
  });

  // Se copiaban las claves nuevas en español a los dos ficheros.
  it("el inglés no lleva español", () => {
    const strings = JSON.stringify(en).match(/"[^"]*[áéíóúñ¿¡][^"]*"/gi) ?? [];
    expect(strings).toEqual([]);
  });

  it("toda clave usada en el código existe", () => {
    const known = new Set(flatten(es));
    const missing = Object.entries(sources).flatMap(([file, src]) =>
      [...String(src).matchAll(USED)]
        .map((m) => m[1])
        .filter((key) => !known.has(key) && !known.has(`${key}_other`))
        .map((key) => `${file}: ${key}`),
    );
    expect(missing).toEqual([]);
  });
});
