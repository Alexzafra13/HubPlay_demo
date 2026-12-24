import type { AdminDisk } from "@/api/types";

/** El disco que antes se llena. Sumarlos escondería uno lleno tras otro vacío. */
export function fullestDisk(disks: AdminDisk[]): (AdminDisk & { ratio: number }) | undefined {
  return disks
    .filter((d) => d.total_bytes > 0)
    .map((d) => ({ ...d, ratio: d.used_bytes / d.total_bytes }))
    .sort((a, b) => b.ratio - a.ratio)[0];
}
