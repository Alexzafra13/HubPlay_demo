const UNITS = ["B", "KB", "MB", "GB", "TB"];

/** Base 1024: "512 B", "3 KB", "1.5 GB". `empty` para 0, negativo o desconocido. */
export function formatBytes(n: number | null | undefined, empty = "0 B"): string {
  if (!n || n < 0 || !Number.isFinite(n)) return empty;
  let i = 0;
  while (n >= 1024 && i < UNITS.length - 1) {
    n /= 1024;
    i++;
  }
  return i <= 1 ? `${Math.round(n)} ${UNITS[i]}` : `${n.toFixed(1)} ${UNITS[i]}`;
}
