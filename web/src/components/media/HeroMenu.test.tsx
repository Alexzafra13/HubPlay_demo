// HeroMenu: cumple a mano el contrato de los popups que espera el
// cristal (data-open / data-ending-style) y se desmonta al cerrar.
// En jsdom no hay WebGL: el menú se comporta como una lista normal.
import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import "@/i18n";
import { HeroMenu } from "./HeroMenu";

function setup() {
  const onEdit = vi.fn();
  render(
    <HeroMenu
      items={[
        { label: "Editar", icon: null, onClick: onEdit },
        { label: "Borrar", icon: null, onClick: vi.fn(), variant: "danger" },
      ]}
    />,
  );
  return { onEdit, trigger: screen.getByRole("button", { name: /más opciones|more options/i }) };
}

describe("HeroMenu", () => {
  it("abre con data-open y enfoca el primer elemento", () => {
    const { trigger } = setup();
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    const menu = screen.getByRole("menu");
    expect(menu.parentElement).toHaveAttribute("data-open");
    expect(screen.getByRole("menuitem", { name: "Editar" })).toHaveFocus();
  });

  it("elegir un elemento lo ejecuta y cierra el menú", async () => {
    const { onEdit, trigger } = setup();
    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole("menuitem", { name: "Editar" }));
    expect(onEdit).toHaveBeenCalledOnce();
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
  });

  it("Escape cierra y devuelve el foco al botón", async () => {
    const { trigger } = setup();
    fireEvent.click(trigger);
    fireEvent.keyDown(document, { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    expect(trigger).toHaveFocus();
  });

  it("se coloca en coordenadas de ventana y se cierra al desplazar", async () => {
    // El lienzo del cristal sobresale de la caja: en el flujo de la
    // página la ensanchaba y la pantalla bailaba al abrir.
    Object.defineProperty(window, "scrollY", { value: 500, configurable: true });
    const { trigger } = setup();
    trigger.getBoundingClientRect = () => ({ top: 400, bottom: 448, left: 20, right: 68, width: 48, height: 48, x: 20, y: 400, toJSON: () => ({}) });
    fireEvent.click(trigger);
    const content = screen.getByRole("menu").parentElement!;
    expect(content).toHaveClass("fixed");
    expect(content.style.top).toBe(`${400 - 8 - (2 * 40 + 12)}px`);
    fireEvent.scroll(window);
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
    Object.defineProperty(window, "scrollY", { value: 0, configurable: true });
  });
});
