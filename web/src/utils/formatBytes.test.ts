import { describe, expect, it } from "vitest";
import { formatBytes } from "./formatBytes";

describe("formatBytes", () => {
  it.each([
    [512, "512 B"],
    [1536, "2 KB"],
    [5 * 1024 ** 2, "5.0 MB"],
    [1.5 * 1024 ** 3, "1.5 GB"],
    [2 * 1024 ** 5, "2048.0 TB"],
  ])("%d → %s", (n, want) => {
    expect(formatBytes(n)).toBe(want);
  });

  it("usa el texto de vacío para 0, negativos y desconocidos", () => {
    expect(formatBytes(0)).toBe("0 B");
    expect(formatBytes(undefined, "—")).toBe("—");
    expect(formatBytes(-1, "")).toBe("");
    expect(formatBytes(NaN)).toBe("0 B");
  });
});
