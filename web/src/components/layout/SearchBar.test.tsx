import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import "@/i18n";

vi.mock("@/api/client", () => ({
  api: new Proxy({}, { get: () => vi.fn().mockResolvedValue([]) }),
}));

import { SearchBar } from "./SearchBar";

function LocationProbe() {
  const { pathname, search } = useLocation();
  return <output data-testid="location">{pathname + search}</output>;
}

function renderAt(path: string) {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[path]}>
        <SearchBar />
        <LocationProbe />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("SearchBar", () => {
  it("en Películas y Series filtra la página en vez de ir a resultados", async () => {
    for (const path of ["/movies", "/series"]) {
      const view = renderAt(path);
      fireEvent.click(screen.getByRole("button", { name: /Buscar|Search/ }));
      await userEvent.type(screen.getByRole("textbox"), "dune");
      expect(screen.getByRole("textbox")).toHaveValue("dune");
      expect(screen.getByTestId("location")).toHaveTextContent(`${path}?q=dune`);
      // Sin panel de resultados: la propia rejilla es el resultado.
      expect(screen.queryByRole("region")).toBeNull();
      fireEvent.submit(screen.getByRole("textbox").closest("form")!);
      expect(screen.getByTestId("location")).toHaveTextContent(`${path}?q=dune`);
      view.unmount();
    }
  });

  it("sale en el resto", () => {
    renderAt("/");
    expect(screen.getAllByRole("button").length).toBeGreaterThan(0);
  });

  it("en la ficha de una película busca en todo el catálogo", () => {
    renderAt("/movies/abc");
    fireEvent.click(screen.getAllByRole("button")[0]);
    const input = screen.getByRole("textbox");
    fireEvent.change(input, { target: { value: "dune" } });
    fireEvent.submit(input.closest("form")!);
    expect(screen.getByTestId("location")).toHaveTextContent("/search?q=dune");
  });

  describe("en el móvil", () => {
    const original = window.matchMedia;
    function asPhone() {
      window.matchMedia = ((q: string) => ({
        matches: q.includes("max-width"),
        media: q,
        addEventListener: () => {},
        removeEventListener: () => {},
      })) as unknown as typeof window.matchMedia;
    }
    afterEach(() => {
      window.matchMedia = original;
      localStorage.clear();
    });

    it("ocupa la barra con Cancelar y Cancelar la cierra", () => {
      asPhone();
      renderAt("/");
      fireEvent.click(screen.getByRole("button", { name: /Buscar|Search/ }));
      const input = screen.getByRole("textbox");
      expect(input).toHaveFocus();
      // 16 px: con menos, Safari hace zoom al enfocar.
      expect(input.className).toContain("text-[16px]");
      fireEvent.click(screen.getByRole("button", { name: /Cancelar|Cancel/ }));
      expect(screen.queryByRole("textbox")).toBeNull();
    });

    it("recuerda lo buscado y al abrir lo ofrece", () => {
      asPhone();
      const first = renderAt("/");
      fireEvent.click(screen.getByRole("button", { name: /Buscar|Search/ }));
      const input = screen.getByRole("textbox");
      fireEvent.change(input, { target: { value: "dune" } });
      fireEvent.submit(input.closest("form")!);
      expect(screen.getByTestId("location")).toHaveTextContent("/search?q=dune");
      first.unmount();

      renderAt("/");
      fireEvent.click(screen.getByRole("button", { name: /Buscar|Search/ }));
      fireEvent.click(screen.getByRole("button", { name: "dune" }));
      expect(screen.getByRole("textbox")).toHaveValue("dune");
    });
  });
});
