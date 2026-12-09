import { afterEach, describe, expect, it, vi } from "vitest";
import { copyText } from "./clipboard";

afterEach(() => vi.unstubAllGlobals());

describe("copyText", () => {
  it("con HTTPS usa el portapapeles del navegador", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("isSecureContext", true);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    expect(await copyText("hola")).toBe(true);
    expect(writeText).toHaveBeenCalledWith("hola");
  });

  // En casa se entra por http://IP:8096: ahí no existe navigator.clipboard.
  it("por HTTP copia con el método antiguo", async () => {
    vi.stubGlobal("isSecureContext", false);
    let copied = "";
    const exec = vi.fn(() => {
      copied = document.querySelector("textarea")?.value ?? "";
      return true;
    });
    Object.defineProperty(document, "execCommand", { value: exec, configurable: true });
    expect(await copyText("enlace")).toBe(true);
    expect(exec).toHaveBeenCalledWith("copy");
    expect(copied).toBe("enlace");
    expect(document.querySelector("textarea")).toBeNull();
  });

  it("si nada funciona devuelve false", async () => {
    vi.stubGlobal("isSecureContext", false);
    Object.defineProperty(document, "execCommand", { value: () => false, configurable: true });
    expect(await copyText("x")).toBe(false);
  });
});
