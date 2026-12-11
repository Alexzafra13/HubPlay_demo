import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@/i18n";
import { BrowseHeader } from "./BrowseHeader";

describe("BrowseHeader", () => {
  it("no pierde letras aunque la búsqueda de fuera llegue con retraso", async () => {
    // `query` no cambia mientras se escribe: así llega la URL, tarde.
    const onQuery = vi.fn();
    render(<BrowseHeader title="Películas" query="" placeholder="Buscar películas..." onQuery={onQuery} />);
    fireEvent.click(screen.getByRole("button", { name: "Buscar películas..." }));
    await userEvent.type(screen.getByRole("searchbox"), "bru");
    expect(screen.getByRole("searchbox")).toHaveValue("bru");
    expect(onQuery).toHaveBeenLastCalledWith("bru");
  });

  it("cerrar borra la búsqueda y vuelve al título", () => {
    const onQuery = vi.fn();
    render(<BrowseHeader title="Películas" query="dune" placeholder="Buscar" onQuery={onQuery} />);
    fireEvent.click(screen.getByRole("button", { name: /cerrar búsqueda|close search/i }));
    expect(onQuery).toHaveBeenLastCalledWith("");
    expect(screen.getByRole("heading", { name: "Películas" })).toBeVisible();
    expect(screen.queryByRole("searchbox")).toBeNull();
  });
});
