import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";
import type { ItemDetail } from "@/api/types";

const mocks = vi.hoisted(() => ({ getIdentifyFile: vi.fn() }));
vi.mock("@/api/client", () => ({ api: mocks }));

import { FileInfoDialog } from "./FileInfoDialog";

const item = {
  id: "p1",
  type: "movie",
  path: "/media/Peliculas/ash 1.mkv",
  duration_ticks: 95 * 600_000_000,
  media_streams: [
    { type: "video", codec: "hevc", width: 3840, height: 1600, hdr_type: "HDR10" },
    { type: "audio", codec: "eac3", channels: 6, language: "spa", title: null },
    { type: "subtitle", codec: "subrip", language: "eng", title: null },
  ],
} as unknown as ItemDetail;

function open() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <FileInfoDialog isOpen onClose={vi.fn()} item={item} />
    </QueryClientProvider>,
  );
}

describe("FileInfoDialog", () => {
  beforeEach(() => mocks.getIdentifyFile.mockReset().mockResolvedValue({ embedded_title: "Ash" }));

  it("enseña el fichero, sus pistas y el título que lleva dentro", async () => {
    open();
    expect(screen.getByText("ash 1.mkv")).toBeInTheDocument();
    expect(screen.getByText(/95 min · (Español|Spanish) · 3840×1600/)).toBeInTheDocument();
    expect(screen.getByText("HEVC · HDR10")).toBeInTheDocument();
    expect(screen.getByText(/5\.1/)).toBeInTheDocument();
    expect(screen.getByText(/(Inglés|English) · SUBRIP/)).toBeInTheDocument();
    expect(await screen.findByText(/: Ash$/)).toBeInTheDocument();
  });
});
