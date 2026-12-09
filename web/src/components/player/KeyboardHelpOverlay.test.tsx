import { describe, it, expect, vi, afterEach } from "vitest";
import { render } from "@testing-library/react";
import { KeyboardHelpOverlay } from "./KeyboardHelpOverlay";

describe("KeyboardHelpOverlay", () => {
  const playerKeydown = vi.fn();
  afterEach(() => {
    window.removeEventListener("keydown", playerKeydown);
    playerKeydown.mockReset();
  });

  // PB-33: el foco no entra en el overlay al abrirlo con "?"; Escape
  // llegaba al atajo del reproductor y lo cerraba entero.
  it("Escape con el foco fuera cierra la ayuda y no llega al reproductor", () => {
    window.addEventListener("keydown", playerKeydown);
    const onClose = vi.fn();
    render(<KeyboardHelpOverlay onClose={onClose} />);

    document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));

    expect(onClose).toHaveBeenCalledOnce();
    expect(playerKeydown).not.toHaveBeenCalled();
  });
});
