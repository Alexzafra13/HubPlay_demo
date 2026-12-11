import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { GlassPanel } from "./GlassPanel";

describe("GlassPanel", () => {
  it("con ratón usa el cristal de WebGL", () => {
    render(<GlassPanel data-testid="p">hola</GlassPanel>);
    expect(screen.getByTestId("p")).toHaveAttribute("data-glass-host");
    expect(screen.getByText("hola")).toBeInTheDocument();
  });

  it("en pantalla táctil es CSS, sin capa WebGL", () => {
    const mm = window.matchMedia;
    window.matchMedia = ((q: string) => ({
      ...mm(q),
      matches: q === "(pointer: coarse)",
    })) as typeof mm;
    try {
      render(
        <GlassPanel data-testid="p" className="p-4">
          hola
        </GlassPanel>,
      );
      const p = screen.getByTestId("p");
      expect(p).not.toHaveAttribute("data-glass-host");
      expect(p.className).toContain("backdrop-blur-md");
      expect(p.className).toContain("p-4");
    } finally {
      window.matchMedia = mm;
    }
  });

  it("flat: mismo tono sin desenfoque ni WebGL (cajas altas de Ajustes)", () => {
    render(
      <GlassPanel flat data-testid="p">
        hola
      </GlassPanel>,
    );
    const p = screen.getByTestId("p");
    expect(p).toHaveAttribute("data-glass-panel", "flat");
    expect(p).not.toHaveAttribute("data-glass-host");
    expect(p.className).not.toContain("backdrop-blur");
  });
});
