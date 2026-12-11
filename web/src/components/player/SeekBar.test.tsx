import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SeekBar } from "./SeekBar";

describe("SeekBar", () => {
  it("con los controles ocultos no sigue al vídeo y al mostrarse se pone al día", () => {
    const onSeek = vi.fn();
    const props = { duration: 100, buffered: 0, onSeek };
    const { rerender } = render(<SeekBar {...props} currentTime={10} visible={false} />);
    const slider = screen.getByRole("slider");
    expect(slider).toHaveValue("10");

    rerender(<SeekBar {...props} currentTime={50} visible={false} />);
    expect(slider).toHaveValue("10");

    rerender(<SeekBar {...props} currentTime={50} visible />);
    expect(slider).toHaveValue("50");

    rerender(<SeekBar {...props} currentTime={60} visible />);
    expect(slider).toHaveValue("60");
  });
});
