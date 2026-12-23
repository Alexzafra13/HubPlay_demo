import { expect, it } from "vitest";

// El compilador de React se salta en silencio lo que no entiende. Con Babel 8
// eran todos los componentes con valores por defecto, reproductor incluido.
function Probe({ label = "hola" }: { label?: string }) {
  return <p>{label}</p>;
}

it("el compilador de React optimiza componentes con valores por defecto", () => {
  expect(Probe.toString()).toMatch(/\$\[0\]/);
});
