import { describe, expect, it } from "vitest";
import { isWholeLibrary, newChannel, nextNumber, switchTemplate, toggle } from "./presets";

describe("plantillas", () => {
  it("un canal nuevo trae los ajustes de su plantilla", () => {
    const c = newChannel("series", 3);
    expect(c).toMatchObject({ name: "HubPlay Series", number: 3, template: "series", enabled: true, options: { advance_episodes: true } });
  });
  it("cambiar de plantilla respeta el nombre que puso el admin", () => {
    const fresh = switchTemplate(newChannel("cinema", 1), "kids");
    expect(fresh.name).toBe("HubPlay Kids");
    const renamed = switchTemplate({ ...newChannel("cinema", 1), name: "Noches de cine" }, "kids");
    expect(renamed.name).toBe("Noches de cine");
    expect(renamed.template).toBe("kids");
  });
});

describe("contenido", () => {
  it("vacío es toda la biblioteca", () => {
    expect(isWholeLibrary({})).toBe(true);
    expect(isWholeLibrary({ genres: [] })).toBe(true);
    expect(isWholeLibrary({ genres: ["Acción"] })).toBe(false);
  });
  it("toggle", () => {
    expect(toggle(undefined, "a")).toEqual(["a"]);
    expect(toggle(["a", "b"], "a")).toEqual(["b"]);
  });
  it("siguiente número", () => {
    expect(nextNumber([])).toBe(1);
    expect(nextNumber([newChannel("cinema", 4), newChannel("series", 2)])).toBe(5);
  });
});
