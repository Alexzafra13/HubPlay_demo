// logoInfo — lo que se sabe de un logo ya cargado: si es cuadrado (llena
// el hueco), su color medio (tiñe la tarjeta del canal) y su fondo. Se
// calcula una vez por URL y se comparte entre todas las tarjetas.

export interface LogoInfo {
  /** Cuadrado y con fondo propio: puede llenar el hueco sin perder nada. */
  square: boolean;
  /** #rrggbb, o null si no se pudo leer la imagen. */
  tint: string | null;
  /** Color de su fondo si es liso y opaco; null si es transparente o no lo es. */
  backdrop: string | null;
}

const cache = new Map<string, LogoInfo>();

export function cachedLogoInfo(url: string | null | undefined): LogoInfo | undefined {
  return url ? cache.get(url) : undefined;
}

export function readLogoInfo(url: string, img: HTMLImageElement): LogoInfo {
  const hit = cache.get(url);
  if (hit) return hit;
  const ratio = img.naturalWidth / Math.max(1, img.naturalHeight);
  const px = thumbnail(img);
  const corners = px ? cornerColors(px) : null;
  const transparent = corners?.some((c) => c[3] < 128) ?? false;
  const info: LogoInfo = {
    square: Math.abs(ratio - 1) < 0.12 && !transparent,
    tint: px ? averageColor(px) : null,
    backdrop: corners ? flatColor(corners) : null,
  };
  cache.set(url, info);
  return info;
}

/** Si un color es tan oscuro que se pierde sobre el fondo de la app. */
function isDark(hex: string): boolean {
  const v = (i: number) => parseInt(hex.slice(i, i + 2), 16);
  return 0.299 * v(1) + 0.587 * v(3) + 0.114 * v(5) < 55;
}

/** Fondo de una tarjeta con ese logo; `color`, el que lleva si no hay logo. */
export function logoBackground(info: LogoInfo | undefined, color: string | null): string | undefined {
  // El logo trae su propio fondo liso: la tarjeta lo continúa y no se ve el recorte.
  if (info?.backdrop) return info.backdrop;
  // Un logo negro sobre fondo oscuro no se lee.
  if (info?.tint && isDark(info.tint)) return "linear-gradient(160deg, #eef1f5, #c9d0d9)";
  const tint = info?.tint ?? color;
  if (!tint) return undefined;
  return `radial-gradient(130% 130% at 50% 0%, ${tint}47, ${tint}14 75%), #0e1217`;
}

const SIZE = 8;

// Miniatura de 8×8: barata y basta para un color. Los logos vienen del
// propio servidor, así que el canvas se puede leer.
function thumbnail(img: HTMLImageElement): Uint8ClampedArray | null {
  try {
    const c = document.createElement("canvas");
    c.width = c.height = SIZE;
    const ctx = c.getContext("2d", { willReadFrequently: true });
    if (!ctx) return null;
    ctx.drawImage(img, 0, 0, SIZE, SIZE);
    return ctx.getImageData(0, 0, SIZE, SIZE).data;
  } catch {
    return null;
  }
}

function averageColor(px: Uint8ClampedArray): string | null {
  let r = 0, g = 0, b = 0, n = 0;
  for (let i = 0; i < px.length; i += 4) {
    if (px[i + 3] < 128) continue;
    r += px[i]; g += px[i + 1]; b += px[i + 2]; n++;
  }
  return n === 0 ? null : toHex(r / n, g / n, b / n);
}

function cornerColors(px: Uint8ClampedArray): number[][] {
  const last = SIZE - 1;
  return [0, last, last * SIZE, SIZE * SIZE - 1].map((p) => Array.from(px.slice(p * 4, p * 4 + 4)));
}

// Las cuatro esquinas opacas y casi iguales: fondo liso.
function flatColor(corners: number[][]): string | null {
  if (corners.some((c) => c[3] < 250)) return null;
  const [r, g, b] = [0, 1, 2].map((ch) => corners.map((c) => c[ch]));
  if ([r, g, b].some((v) => Math.max(...v) - Math.min(...v) > 24)) return null;
  const mean = (v: number[]) => v.reduce((a, x) => a + x, 0) / v.length;
  return toHex(mean(r), mean(g), mean(b));
}

function toHex(r: number, g: number, b: number): string {
  return `#${[r, g, b].map((v) => Math.round(v).toString(16).padStart(2, "0")).join("")}`;
}
