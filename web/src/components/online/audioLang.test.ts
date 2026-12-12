import { describe, expect, it } from "vitest";
import { sortByLanguage, sourceLanguages } from "./audioLang";

const c = (key: string, langs: string[]) => ({ key, addon: "A", label: key, web_ready: true, langs });

describe("sortByLanguage", () => {
  const list = [c("hin", ["hin", "eng"]), c("nada", []), c("multi", ["mul"]), c("esp", ["spa"]), c("esp2", ["eng", "spa"])];

  it("pone primero las del idioma, luego multi, luego las que no dicen nada", () => {
    expect(sortByLanguage(list, "es").map((x) => x.key)).toEqual(["esp", "esp2", "multi", "nada", "hin"]);
  });

  it("sin idioma deja el orden del servidor", () => {
    expect(sortByLanguage(list, "").map((x) => x.key)).toEqual(list.map((x) => x.key));
  });
});

describe("sourceLanguages", () => {
  it("los idiomas citados, los más comunes primero y sin multi", () => {
    expect(sourceLanguages([c("a", ["hin", "eng"]), c("b", ["eng", "mul"]), c("d", ["spa"])])).toEqual(["eng", "hin", "spa"]);
  });
});
