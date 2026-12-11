import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, useLocation } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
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
  it("no sale en Películas ni en Series: la página lleva su propia lupa", () => {
    renderAt("/movies");
    expect(screen.queryByRole("button")).toBeNull();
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
});
