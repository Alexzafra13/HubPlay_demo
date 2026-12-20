import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import "@/i18n";
import { OnlineCard } from "./OnlineCard";

describe("OnlineCard", () => {
  it("dice 'otro idioma' solo si el servidor lo sabe", () => {
    const { rerender } = render(
      <MemoryRouter>
        <OnlineCard title={{ id: "tmdb:1", type: "series", title: "Orgullo y prejuicio", source: "online", other_lang: true }} />
      </MemoryRouter>,
    );
    expect(screen.getByText(/Otro idioma|Other language/)).toBeInTheDocument();
    rerender(
      <MemoryRouter>
        <OnlineCard title={{ id: "tt2", type: "movie", title: "Dexter", source: "online" }} />
      </MemoryRouter>,
    );
    expect(screen.queryByText(/Otro idioma|Other language/)).toBeNull();
  });
});
