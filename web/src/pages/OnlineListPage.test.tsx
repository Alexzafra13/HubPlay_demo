import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import "@/i18n";
import OnlineListPage from "./OnlineListPage";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({ api: { getOnlineHome: vi.fn(), getOnlineList: vi.fn() } }));

const LIST = { addon: "a1", addon_name: "Listas", type: "movie" as const, id: "nfx", name: "Netflix", genres: ["Drama", "Acción"], paged: true };

function renderAt(path: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/online/list/:addon/:type/:id" element={<OnlineListPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe("OnlineListPage", () => {
  it("pinta la lista con su add-on y filtra por género pidiendo desde el principio", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValue({ rails: [], lists: [LIST] });
    vi.mocked(api.getOnlineList).mockImplementation(async (_l, o) =>
      o.genre === "Drama"
        ? { items: [{ id: "tt2", type: "movie", title: "Drama 1", source: "online" }], next: null }
        : { items: [{ id: "tt1", type: "movie", title: "Roma", source: "online" }], next: 100 },
    );
    renderAt("/online/list/a1/movie/nfx");

    expect(await screen.findByRole("heading", { name: /Netflix · (Películas|Movies)/ })).toBeInTheDocument();
    expect(screen.getByText("Listas")).toBeInTheDocument();
    expect(await screen.findByTestId("online-card")).toHaveAttribute("href", "/online/movie/tt1");
    expect(api.getOnlineList).toHaveBeenCalledWith({ addon: "a1", type: "movie", id: "nfx" }, expect.objectContaining({ skip: 0, genre: "" }));

    fireEvent.click(screen.getByRole("button", { name: /Género|Genre/ }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: "Drama" }));
    expect(await screen.findByTestId("online-card")).toHaveAttribute("href", "/online/movie/tt2");
    expect(api.getOnlineList).toHaveBeenLastCalledWith(
      { addon: "a1", type: "movie", id: "nfx" },
      expect.objectContaining({ skip: 0, genre: "Drama" }),
    );
  });

  it("si el add-on ya no da la lista lo dice", async () => {
    vi.mocked(api.getOnlineHome).mockResolvedValue({ rails: [], lists: [] });
    vi.mocked(api.getOnlineList).mockResolvedValue({ items: [], next: null });
    renderAt("/online/list/a1/movie/nfx");
    expect(await screen.findByText(/Esta lista ya no está|This list is gone/)).toBeInTheDocument();
  });
});
