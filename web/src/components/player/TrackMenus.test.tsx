import { StrictMode } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import "@/i18n";
import { SettingsButton, TrackButton } from "./TrackMenus";

// Avisar desde dentro del actualizador de estado repetía el aviso.
describe("los menús avisan una vez al abrir y otra al cerrar", () => {
  const toggleTwice = () => {
    fireEvent.click(screen.getAllByRole("button")[0]);
    fireEvent.click(screen.getAllByRole("button")[0]);
  };

  it("pistas", () => {
    const onOpenChange = vi.fn();
    render(
      <StrictMode>
        <TrackButton label="Audio" icon={() => null} options={[{ id: 0, label: "Español" }]} currentId={0} onSelect={vi.fn()} onOpenChange={onOpenChange} />
      </StrictMode>,
    );
    toggleTwice();
    expect(onOpenChange.mock.calls).toEqual([[true], [false]]);
  });

  it("ajustes", () => {
    const onOpenChange = vi.fn();
    render(
      <StrictMode>
        <SettingsButton qualityLevels={[]} currentQuality={-1} playbackRate={1} onOpenChange={onOpenChange} />
      </StrictMode>,
    );
    toggleTwice();
    expect(onOpenChange.mock.calls).toEqual([[true], [false]]);
  });
});
