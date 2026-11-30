import { useIsMobile } from "./useIsMobile";

/**
 * How many rows a list shows at once, by device. Phones get fewer so a
 * long list doesn't turn the page into an endless scroll; desktops get
 * more because the screen holds them. Breakpoint = Tailwind `md`.
 *
 * Presets keep the admin consistent instead of each panel inventing
 * its own number:
 *   table — dense paged tables (audit log)
 *   rows  — scannable lists with "show more" (channels)
 *   lines — log lines kept on screen
 */
const PRESETS = {
  table: { mobile: 10, desktop: 25 },
  rows: { mobile: 25, desktop: 60 },
  lines: { mobile: 100, desktop: 300 },
} as const;

export type ListSizePreset = keyof typeof PRESETS;

export function useListSize(preset: ListSizePreset): number {
  const isMobile = useIsMobile();
  const p = PRESETS[preset];
  return isMobile ? p.mobile : p.desktop;
}
