// MobileTabBar: la pestaña marcada sigue a la ruta (la lente de cristal
// viaja a la que tiene aria-selected; en jsdom no hay WebGL y no pinta).
import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import "@/i18n";
import { MobileTabBar } from "./MobileTabBar";

function selectedAt(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <MobileTabBar />
    </MemoryRouter>,
  );
  return screen
    .getAllByRole("tab")
    .filter((tab) => tab.getAttribute("aria-selected") === "true")
    .map((tab) => tab.getAttribute("href"));
}

describe("MobileTabBar", () => {
  it("marca solo Inicio en la portada", () => {
    expect(selectedAt("/")).toEqual(["/"]);
  });

  it("marca la sección por prefijo de ruta", () => {
    expect(selectedAt("/movies/abc")).toEqual(["/movies"]);
  });

  it("no marca nada fuera de las secciones", () => {
    expect(selectedAt("/settings")).toEqual([]);
  });
});
