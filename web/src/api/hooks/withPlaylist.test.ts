import { afterEach, expect, it, vi } from "vitest";
import { api } from "../client";
import type { Library } from "../types";
import { withPlaylist } from "./media";

afterEach(() => vi.restoreAllMocks());

it("si falla la subida del archivo no queda una biblioteca vacía", async () => {
  vi.spyOn(api, "uploadPlaylist").mockRejectedValue(new Error("red"));
  const del = vi.spyOn(api, "deleteLibrary").mockResolvedValue(undefined);
  await expect(withPlaylist({ id: "l1" } as Library, new File([""], "l.m3u"))).rejects.toThrow("red");
  expect(del).toHaveBeenCalledWith("l1");
});
