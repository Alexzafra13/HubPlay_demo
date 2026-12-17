import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import i18n from "@/i18n";
import OnlineDetail from "./OnlineDetail";
import { api } from "@/api/client";

vi.mock("@/api/client", () => ({
  api: {
    getOnlineMeta: vi.fn(),
    getOnlineStreams: vi.fn(),
    getMyPreferences: vi.fn().mockResolvedValue({}),
  },
}));

function renderDetail() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={["/online/movie/tt1"]}>
        <Routes>
          <Route path="/online/:type/:id" element={<OnlineDetail />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(async () => {
  await i18n.changeLanguage("en");
});

describe("Ficha online: idioma del audio", () => {
  it("no ofrece castellano si ninguna fuente lo tiene; elige inglés", async () => {
    await i18n.changeLanguage("es");
    vi.mocked(api.getOnlineMeta).mockResolvedValue({
      title: { id: "tt1", type: "movie", title: "Avatar", source: "online" },
      episodes: [],
    } as never);
    vi.mocked(api.getOnlineStreams).mockResolvedValue({
      candidates: [{ key: "a", addon: "A", label: "Hindi-English", web_ready: true, langs: ["hin", "eng"] }],
    });
    renderDetail();
    expect(await screen.findByRole("button", { name: /Idioma del audio|Audio language/ })).toHaveTextContent(/Inglés|English/);
    expect(screen.queryByText(/^Español$/)).not.toBeInTheDocument();
  });

});

describe("Ficha online: reparto y relacionadas", () => {
  it("enseña el reparto con foto y las relacionadas, como la ficha local", async () => {
    vi.mocked(api.getOnlineMeta).mockResolvedValue({
      title: { id: "tt1", type: "movie", title: "Origen", source: "online" },
      people: [{ name: "Leonardo DiCaprio", character: "Cobb", photo_url: "/api/v1/addons/image/l" }],
      related: [{ id: "tmdb:157336", type: "movie", title: "Interstellar", source: "online", year: 2014 }],
      episodes: [],
    } as never);
    vi.mocked(api.getOnlineStreams).mockResolvedValue({ candidates: [] });
    renderDetail();
    expect(await screen.findByText("Leonardo DiCaprio")).toBeInTheDocument();
    expect(screen.getByText("Cobb")).toBeInTheDocument();
    const card = screen.getByTestId("online-card");
    expect(card).toHaveAttribute("href", "/online/movie/tmdb%3A157336");
  });
});
