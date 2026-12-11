import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { GlassSelect } from "./GlassSelect";

const OPTS = [
  { value: "user", label: "Usuario" },
  { value: "admin", label: "Administrador" },
];

describe("GlassSelect", () => {
  it("con ratón es un menú: muestra la opción elegida y cambia al pulsar otra", () => {
    const onChange = vi.fn();
    render(<GlassSelect label="Rol" value="user" onChange={onChange} options={OPTS} />);
    const trigger = screen.getByRole("button", { name: "Rol" });
    expect(trigger).toHaveTextContent("Usuario");
    fireEvent.click(trigger);
    expect(screen.getByRole("menuitemradio", { name: "Usuario" })).toHaveAttribute("aria-checked", "true");
    fireEvent.click(screen.getByRole("menuitemradio", { name: "Administrador" }));
    expect(onChange).toHaveBeenCalledWith("admin");
  });

  it("con listas largas sigue siendo un select nativo", () => {
    const many = Array.from({ length: 20 }, (_, i) => ({ value: String(i), label: `Opción ${i}` }));
    const onChange = vi.fn();
    render(<GlassSelect label="País" value="3" onChange={onChange} options={many} />);
    const select = screen.getByRole("combobox", { name: "País" });
    fireEvent.change(select, { target: { value: "7" } });
    expect(onChange).toHaveBeenCalledWith("7");
  });

  it("en pantalla táctil sigue siendo un select nativo", () => {
    const mm = window.matchMedia;
    window.matchMedia = ((q: string) => ({ ...mm(q), matches: q === "(pointer: coarse)" })) as typeof mm;
    try {
      render(<GlassSelect label="Rol" value="user" onChange={vi.fn()} options={OPTS} className="px-2 w-full" />);
      const select = screen.getByRole("combobox", { name: "Rol" });
      expect(select).toHaveValue("user");
      // El className va al propio select: en un envoltorio el relleno salía doble.
      expect(select).toHaveClass("px-2", "w-full");
      expect(select.parentElement).not.toHaveClass("px-2");
    } finally {
      window.matchMedia = mm;
    }
  });
});
