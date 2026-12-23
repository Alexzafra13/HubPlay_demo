const DAY = 86_400_000;

/** "hace 3 h", "ayer", "ahora"… en el idioma de la interfaz. A partir de un
 *  mes, la fecha. "—" si no hay hora válida. */
export function relativeTime(iso: string, locale: string, now = Date.now()): string {
  const then = Date.parse(iso);
  if (Number.isNaN(then)) return "—";
  // Un reloj adelantado (otro servidor) no es "dentro de 2 min".
  const age = Math.max(0, now - then);
  if (age >= 30 * DAY) return new Date(then).toLocaleDateString(locale);
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: "auto", style: "short" });
  const minutes = Math.floor(age / 60_000);
  if (minutes < 1) return rtf.format(0, "second");
  if (minutes < 60) return rtf.format(-minutes, "minute");
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return rtf.format(-hours, "hour");
  return rtf.format(-Math.floor(hours / 24), "day");
}
