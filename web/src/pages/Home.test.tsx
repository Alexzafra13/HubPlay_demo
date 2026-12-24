import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import "@/i18n";

const mocks = vi.hoisted(() => ({ useHomeHero: vi.fn(), useHomeRows: vi.fn() }));

vi.mock("@/api/hooks", () => ({ useHomeHero: mocks.useHomeHero }));

// Cada fila dice cuál es, para mirar el orden.
vi.mock("@/components/home", () => {
  const row = (id: string) => () => <div data-testid="row">{id}</div>;
  return {
    HeroBanner: ({ items }: { items: unknown[] }) => <div data-testid="hero">{items.length}</div>,
    HeroSkeleton: () => <div data-testid="hero-skeleton" />,
    ContinueWatchingRail: row("continue"),
    LiveNowRail: row("live"),
    RecentRail: row("recent"),
    RecommendedRail: row("recommended"),
    PeerRecentRail: row("friends"),
    useHomeRows: mocks.useHomeRows,
  };
});
vi.mock("@/components/online", () => {
  const row = (id: string) => () => <div data-testid="row">{id}</div>;
  return {
    TrendingRow: row("trending"),
    CinemaRow: row("cinema"),
    PlatformsRow: row("platforms"),
    AddonListRow: ({ id }: { id: string }) => <div data-testid="row">{id}</div>,
  };
});

import Home from "./Home";

function setHero(over: object) {
  mocks.useHomeHero.mockReturnValue({ data: undefined, isLoading: false, isError: false, refetch: vi.fn(), ...over });
}
function setRows(over: object) {
  mocks.useHomeRows.mockReturnValue({ rows: [], isError: false, refetch: vi.fn(), ...over });
}

beforeEach(() => {
  setHero({ data: [] });
  setRows({});
});

describe("Home page", () => {
  it("pinta el hueco de la portada mientras carga y luego sus títulos", () => {
    setHero({ isLoading: true });
    const { rerender } = render(<Home />);
    expect(screen.queryByTestId("hero")).not.toBeInTheDocument();
    expect(screen.getByTestId("hero-skeleton")).toBeInTheDocument();

    setHero({ data: [{ id: "a" }, { id: "b" }] });
    rerender(<Home />);
    expect(screen.getByTestId("hero")).toHaveTextContent("2");
  });

  it("pinta las filas en el orden de la persona, sin las apagadas", () => {
    setRows({
      rows: [
        { id: "platforms", visible: true },
        { id: "list:a1/movie/x", visible: true },
        { id: "live", visible: false },
        ...["recent", "continue", "cinema", "friends", "trending", "recommended"].map((id) => ({ id, visible: true })),
      ],
    });
    render(<Home />);
    expect(screen.getAllByTestId("row").map((r) => r.textContent)).toEqual([
      "platforms", "a1/movie/x", "recent", "continue", "cinema", "friends", "trending", "recommended",
    ]);
  });

  it("si solo falla la portada, las filas siguen", () => {
    setHero({ isError: true });
    setRows({ rows: [{ id: "recent", visible: true }] });
    render(<Home />);
    expect(screen.getByTestId("row")).toBeInTheDocument();
  });

  it("ofrece reintentar cuando fallan la portada y las filas", () => {
    const refetchHero = vi.fn();
    const refetchRows = vi.fn();
    setHero({ isError: true, refetch: refetchHero });
    setRows({ rows: undefined, isError: true, refetch: refetchRows });
    render(<Home />);
    expect(screen.queryByTestId("hero")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /reintentar|retry/i }));
    expect(refetchHero).toHaveBeenCalledTimes(1);
    expect(refetchRows).toHaveBeenCalledTimes(1);
  });
});
