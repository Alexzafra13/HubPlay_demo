import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";

vi.mock("@/api/client", () => ({
  api: new Proxy({}, { get: () => vi.fn().mockResolvedValue([]) }),
}));

import { SearchBar } from "./SearchBar";

function renderAt(path: string) {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[path]}>
        <SearchBar />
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
});
