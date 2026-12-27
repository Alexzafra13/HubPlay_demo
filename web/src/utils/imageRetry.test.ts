import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { api } from "@/api/client";
import { retryImage } from "./imageRetry";

const POSTER = "/api/v1/images/file/abc?w=480";

function brokenImage(src: string) {
  const img = document.createElement("img");
  const failed = vi.fn();
  img.addEventListener("error", failed);
  img.src = src;
  document.body.append(img);
  const reload = vi.spyOn(img, "src", "set");
  img.dispatchEvent(new Event("error"));
  return { img, failed, reload };
}

describe("retryImage", () => {
  beforeEach(() => document.addEventListener("error", retryImage, true));
  afterEach(() => {
    document.removeEventListener("error", retryImage, true);
    document.body.replaceChildren();
    vi.restoreAllMocks();
  });

  it("renueva la sesión y vuelve a cargar la imagen", async () => {
    const load = vi.spyOn(api, "loadImage").mockResolvedValue(new Blob());
    const { img, failed, reload } = brokenImage(POSTER);
    await vi.waitFor(() => expect(img.style.visibility).toBe(""));
    expect(load).toHaveBeenCalledWith("abc?w=480");
    expect(reload).toHaveBeenCalledTimes(1);
    expect(failed).not.toHaveBeenCalled();

    // Una sola vez: si vuelve a fallar, se entera el componente.
    img.dispatchEvent(new Event("error"));
    expect(load).toHaveBeenCalledTimes(1);
    expect(failed).toHaveBeenCalledTimes(1);
  });

  it("avisa del fallo si la imagen no existe", async () => {
    vi.spyOn(api, "loadImage").mockRejectedValue(new Error("404"));
    const { failed, reload } = brokenImage(POSTER);
    await vi.waitFor(() => expect(failed).toHaveBeenCalledTimes(1));
    expect(reload).not.toHaveBeenCalled();
  });

  it("no toca las imágenes de fuera", () => {
    const load = vi.spyOn(api, "loadImage");
    const { failed } = brokenImage("https://example.com/images/file/a.png");
    expect(load).not.toHaveBeenCalled();
    expect(failed).toHaveBeenCalledTimes(1);
  });
});
