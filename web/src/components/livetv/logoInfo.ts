// logoInfo — lo que se sabe de un logo ya cargado: si es cuadrado (llena
// el hueco) y su color medio (tiñe la tarjeta del canal). Se calcula una
// vez por URL y se comparte entre todas las tarjetas.

export interface LogoInfo {
  square: boolean;
  /** #rrggbb, o null si no se pudo leer la imagen. */
  tint: string | null;
}

const cache = new Map<string, LogoInfo>();

export function cachedLogoInfo(url: string | null | undefined): LogoInfo | undefined {
  return url ? cache.get(url) : undefined;
}

export function readLogoInfo(url: string, img: HTMLImageElement): LogoInfo {
  const hit = cache.get(url);
  if (hit) return hit;
  const ratio = img.naturalWidth / Math.max(1, img.naturalHeight);
  const info: LogoInfo = { square: Math.abs(ratio - 1) < 0.12, tint: averageColor(img) };
  cache.set(url, info);
  return info;
}

// Media de los píxeles opacos en una miniatura de 8×8: barato y basta para
// un tinte. Los logos vienen del propio servidor, así que el canvas se puede leer.
function averageColor(img: HTMLImageElement): string | null {
  try {
    const c = document.createElement("canvas");
    c.width = c.height = 8;
    const ctx = c.getContext("2d", { willReadFrequently: true });
    if (!ctx) return null;
    ctx.drawImage(img, 0, 0, 8, 8);
    const px = ctx.getImageData(0, 0, 8, 8).data;
    let r = 0, g = 0, b = 0, n = 0;
    for (let i = 0; i < px.length; i += 4) {
      if (px[i + 3] < 128) continue;
      r += px[i]; g += px[i + 1]; b += px[i + 2]; n++;
    }
    if (n === 0) return null;
    const hex = (v: number) => Math.round(v / n).toString(16).padStart(2, "0");
    return `#${hex(r)}${hex(g)}${hex(b)}`;
  } catch {
    return null;
  }
}
