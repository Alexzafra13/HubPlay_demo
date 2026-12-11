// En jsdom no hay WebGL: el lienzo queda vacío y el control nativo de
// encima sigue haciendo todo (clic, teclado, label, lector).
import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { GlassCheckbox, GlassSwitch } from "./GlassToggle";

describe("GlassCheckbox", () => {
  it("es una casilla nativa que responde a su label", () => {
    const onChange = vi.fn();
    render(
      <label>
        <GlassCheckbox checked={false} onChange={(e) => onChange(e.target.checked)} />
        Activo
      </label>,
    );
    const box = screen.getByRole("checkbox", { name: "Activo" });
    expect(box).not.toBeChecked();
    fireEvent.click(screen.getByText("Activo"));
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it("pasa disabled a la casilla nativa", () => {
    render(<GlassCheckbox checked disabled aria-label="Bloqueada" onChange={() => {}} />);
    const box = screen.getByRole("checkbox", { name: "Bloqueada" });
    expect(box).toBeChecked();
    expect(box).toBeDisabled();
  });
});

describe("GlassSwitch", () => {
  it("es un switch con su estado y cambia al pulsarlo", () => {
    const onChange = vi.fn();
    render(<GlassSwitch checked={false} onChange={onChange} aria-label="Autoplay" />);
    const sw = screen.getByRole("switch", { name: "Autoplay" });
    expect(sw).toHaveAttribute("aria-checked", "false");
    fireEvent.click(sw);
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it("deshabilitado no cambia", () => {
    const onChange = vi.fn();
    render(<GlassSwitch checked onChange={onChange} disabled aria-label="Autoplay" />);
    fireEvent.click(screen.getByRole("switch", { name: "Autoplay" }));
    expect(onChange).not.toHaveBeenCalled();
  });
});
