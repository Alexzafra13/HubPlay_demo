// Aclarar/oscurecer el color del avatar (12 % / 18 %) da el efecto de
// "luz desde arriba" sin cambiar el color del perfil.
export function lighten(hex: string, amount: number): string {
  return shift(hex, amount);
}

export function darken(hex: string, amount: number): string {
  return shift(hex, -amount);
}

function shift(hex: string, amount: number): string {
  const m = /^#?([a-f\d]{2})([a-f\d]{2})([a-f\d]{2})$/i.exec(hex);
  if (!m) return hex;
  const r = clamp(parseInt(m[1], 16) + Math.round(255 * amount));
  const g = clamp(parseInt(m[2], 16) + Math.round(255 * amount));
  const b = clamp(parseInt(m[3], 16) + Math.round(255 * amount));
  return `rgb(${r}, ${g}, ${b})`;
}

function clamp(n: number): number {
  return Math.max(0, Math.min(255, n));
}
