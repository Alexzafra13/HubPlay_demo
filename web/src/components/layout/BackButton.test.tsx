import { afterEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router";
import "@/i18n";
import { BackButton } from "./BackButton";

function Here() {
  return <p data-testid="here">{useLocation().pathname}</p>;
}

function backFrom(entries: string[]) {
  // El índice del historial lo escribe BrowserRouter; aquí a mano.
  window.history.replaceState({ idx: entries.length - 1 }, "");
  render(
    <MemoryRouter initialEntries={entries} initialIndex={entries.length - 1}>
      <BackButton />
      <Here />
    </MemoryRouter>,
  );
  fireEvent.click(screen.getByRole("button"));
  return screen.getByTestId("here").textContent;
}

afterEach(() => window.history.replaceState(null, ""));

describe("BackButton", () => {
  it("vuelve a la pantalla anterior", () => {
    expect(backFrom(["/movies", "/movies/7"])).toBe("/movies");
  });

  it("entrando por enlace directo a una sección de administración, sube a la lista", () => {
    expect(backFrom(["/admin/users"])).toBe("/admin");
  });

  it("entrando por enlace directo a lo demás, va a inicio", () => {
    expect(backFrom(["/admin"])).toBe("/");
  });
});
