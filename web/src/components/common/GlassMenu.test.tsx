// GlassMenu: cumple a mano el contrato de los popups que espera el
// cristal (data-open / data-ending-style) y se desmonta al cerrar.
// En jsdom no hay WebGL: el menú se comporta como una lista normal.
import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { GlassMenu, type GlassMenuItem } from "./GlassMenu";

function setup(items?: GlassMenuItem[]) {
  const onEdit = vi.fn();
  render(
    <GlassMenu
      label="Más opciones"
      trigger="⋮"
      triggerClassName=""
      items={
        items ?? [
          { label: "Editar", onSelect: onEdit },
          { label: "Borrar", onSelect: vi.fn(), danger: true },
        ]
      }
    />,
  );
  return { onEdit, trigger: screen.getByRole("button", { name: "Más opciones" }) };
}

afterEach(() => {
  Object.defineProperty(window, "scrollY", { value: 0, configurable: true });
});

describe("GlassMenu", () => {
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
    trigger.getBoundingClientRect = () =>
      ({ top: 400, bottom: 448, left: 20, right: 68, width: 48, height: 48, x: 20, y: 400, toJSON: () => ({}) }) as DOMRect;
    fireEvent.click(trigger);
    const content = screen.getByRole("menu").parentElement!;
    expect(content).toHaveClass("fixed");
    // jsdom no mide: alto 0, así que arriba del botón a GAP px.
    expect(content.style.top).toBe("392px");
    // Un `scroll` sin moverse (los sintéticos de HubGlass) no cierra.
    fireEvent.scroll(window);
    expect(screen.getByRole("menu")).toBeInTheDocument();
    Object.defineProperty(window, "scrollY", { value: 560, configurable: true });
    fireEvent.scroll(window);
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
  });

  it("en el móvil no se sale por la izquierda con el botón hacia el centro", () => {
    const width = vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(300);
    const screenWidth = vi.spyOn(document.documentElement, "clientWidth", "get").mockReturnValue(430);
    const { trigger } = setup();
    trigger.getBoundingClientRect = () =>
      ({ top: 120, bottom: 156, left: 135, right: 171, width: 36, height: 36, x: 135, y: 120, toJSON: () => ({}) }) as DOMRect;
    fireEvent.click(trigger);
    // A 259 px del borde derecho, un menú de 300 empezaba en -129.
    expect(screen.getByRole("menu").parentElement!.style.right).toBe("122px");
    width.mockRestore();
    screenWidth.mockRestore();
  });

  it("como selector marca la opción elegida y la enfoca", () => {
    const onPick = vi.fn();
    const { trigger } = setup([
      { label: "Desactivados", onSelect: vi.fn(), checked: false },
      { label: "Español", onSelect: onPick, checked: true },
    ]);
    fireEvent.click(trigger);
    const es = screen.getByRole("menuitemradio", { name: "Español" });
    expect(es).toHaveAttribute("aria-checked", "true");
    expect(es).toHaveFocus();
    fireEvent.click(es);
    expect(onPick).toHaveBeenCalledOnce();
  });

  it("una opción desactivada no se ejecuta", () => {
    const onDel = vi.fn();
    const { trigger } = setup([
      { label: "Editar", onSelect: vi.fn() },
      { label: "Borrar", onSelect: onDel, disabled: true },
    ]);
    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole("menuitem", { name: "Borrar" }));
    expect(onDel).not.toHaveBeenCalled();
  });

  it("en pantalla táctil no usa el cristal de WebGL", () => {
    const mm = window.matchMedia;
    window.matchMedia = ((q: string) => ({ ...mm(q), matches: q === "(pointer: coarse)" })) as typeof mm;
    try {
      const { trigger } = setup();
      fireEvent.click(trigger);
      expect(trigger.querySelector("canvas")).toBeNull();
      const panel = screen.getByRole("menu").parentElement!;
      expect(panel).not.toHaveAttribute("data-glass-popup");
      expect(panel.querySelector("canvas")).toBeNull();
    } finally {
      window.matchMedia = mm;
    }
  });

  it("con ratón usa el cristal de WebGL", () => {
    const { trigger } = setup();
    fireEvent.click(trigger);
    expect(trigger.querySelector("canvas")).not.toBeNull();
    expect(screen.getByRole("menu").parentElement).toHaveAttribute("data-glass-popup");
  });

  it("el lienzo del botón no se monta hasta acercarse (tablas llenas de selectores)", () => {
    const { trigger } = setup();
    expect(trigger.querySelector("canvas")).toBeNull();
    fireEvent.pointerEnter(trigger);
    expect(trigger.querySelector("canvas")).not.toBeNull();
  });
});
