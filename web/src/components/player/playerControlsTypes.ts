import type { TrickplayManifest } from "@/hooks/useTrickplay";

export interface SubtitleTrack {
  id: number;
  name: string;
  lang: string;
  // burnIn marks a subtitle that has to be rendered into the video
  // frames at transcode time (PGS / DVDSUB / ASS) instead of riding
  // as an HLS sub track. The picker decorates these with a hint —
  // "se reinicia el stream" — so the user knows their selection
  // causes a brief reload rather than an instant switch.
  burnIn?: boolean;
}

export interface QualityLevel {
  id: number;
  height: number;
  bitrate: number;
  label: string;
}

// One chapter marker on the seek bar. `startSeconds` is duration-in-
// seconds (already converted from ticks at the call site) so SeekBar
// stays unit-agnostic and doesn't need to know about the 10-million-
// ticks-per-second backend convention.
export interface ChapterMarker {
  startSeconds: number;
  title: string;
}

export interface TrickplayProps {
  manifest: TrickplayManifest;
  spriteURL: string;
}
