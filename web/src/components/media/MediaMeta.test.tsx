import { it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import "@/i18n";
import type { MediaStream } from "@/api/types";
import { MediaMeta } from "./MediaMeta";

// Las panorámicas recortan el alto y salían con menos calidad de la que tienen.
it.each([
  [3840, 1600, "4K"],
  [1920, 800, "1080p"],
  [1440, 1080, "1080p"],
  [1280, 720, "720p"],
])("%i×%i es %s", (width, height, label) => {
  render(<MediaMeta streams={[{ type: "video", codec: "hevc", width, height } as MediaStream]} />);
  expect(screen.getByText(label)).toBeInTheDocument();
});
