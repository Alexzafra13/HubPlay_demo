import { expect, it } from "vitest";
import type { AdminDisk } from "@/api/types";
import { fullestDisk } from "./fullestDisk";

const disk = (mount: string, used_bytes: number, total_bytes: number) =>
  ({ mount, used_bytes, total_bytes }) as unknown as AdminDisk;

it("avisa del disco lleno aunque haya otro grande vacío", () => {
  const worst = fullestDisk([disk("/a", 100, 8000), disk("/b", 95, 100), disk("/c", 0, 0)]);
  expect(worst?.ratio).toBe(0.95);
  expect(fullestDisk([])).toBeUndefined();
});
