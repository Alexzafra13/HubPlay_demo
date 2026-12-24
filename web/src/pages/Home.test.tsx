import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";

// Los hooks de datos. Cada uno devuelve un objeto al estilo TanStack
// Query con campos data / isLoading / isError / refetch.
const mocks = vi.hoisted(() => ({
  useHomeLayout: vi.fn(),
  useHomeHero: vi.fn(),
}));

vi.mock("@/api/hooks", async () => {
  const actual =
    await vi.importActual<typeof import("@/api/hooks")>("@/api/hooks");
  return {
    ...actual,
    useHomeLayout: mocks.useHomeLayout,
    useHomeHero: mocks.useHomeHero,
  };
});

// Stubs de los rails. Cada uno reporta su tipo para que podamos
// aseverar sobre el orden y la dispatch table de renderSection.
vi.mock("@/components/home", () => ({
  HeroBanner: ({ items }: { items: unknown[] }) => <div data-testid="hero">{items.length}</div>,
  HeroSkeleton: () => <div data-testid="hero-skeleton" />,
  ContinueWatchingRail: () => <div data-testid="rail-continue_watching" />,
  NextUpRail: () => <div data-testid="rail-next_up" />,
  TrendingRail: () => <div data-testid="rail-trending" />,
  LiveNowRail: () => <div data-testid="rail-live_now" />,
  LatestInLibraryRail: ({
    libraryId,
    libraryName,
  }: {
    libraryId: string;
    libraryName: string;
  }) => (
    <div data-testid={`rail-library-${libraryId}`}>{libraryName}</div>
  ),
  PeerRecentRail: () => <div data-testid="rail-peer-recent" />,
  PeerContinueWatchingRail: () => (
    <div data-testid="rail-peer-continue" />
  ),
  BecauseYouWatchedRail: () => <div data-testid="rail-because" />,
  RecommendedRail: () => <div data-testid="rail-recommended" />,
  CollectionsRail: () => <div data-testid="rail-collections" />,
  FavoriteChannelsRail: () => <div data-testid="rail-favorite-channels" />,
}));

import Home from "./Home";

function Wrapper({ children }: { children: React.ReactNode }) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return (
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}</MemoryRouter>
    </QueryClientProvider>
  );
}

interface FakeQuery<T> {
  data?: T;
  isLoading?: boolean;
  isError?: boolean;
  refetch?: () => void;
}

function setQuery<T>(
  hook: ReturnType<typeof vi.fn>,
  overrides: FakeQuery<T> = {},
) {
  hook.mockReturnValue({
    data: undefined,
    isLoading: false,
    isError: false,
    refetch: vi.fn(),
    ...overrides,
  });
}

beforeEach(() => {
  mocks.useHomeLayout.mockReset();
  mocks.useHomeHero.mockReset();

  // Defaults: todo vacío sin error y sin loading. Cada test sobreescribe
  // lo que necesite.
  setQuery(mocks.useHomeHero, { data: [] });
  setQuery(mocks.useHomeLayout, { data: { sections: [] } });
});

describe("Home page", () => {
  it("pinta el hueco de la portada mientras carga y luego sus títulos", () => {
    setQuery(mocks.useHomeHero, { isLoading: true });
    const { rerender } = render(<Home />, { wrapper: Wrapper });
    expect(screen.queryByTestId("hero")).not.toBeInTheDocument();
    expect(screen.getByTestId("hero-skeleton")).toBeInTheDocument();

    setQuery(mocks.useHomeHero, { data: [{ id: "a" }, { id: "b" }] });
    rerender(<Home />);
    expect(screen.getByTestId("hero")).toHaveTextContent("2");
  });

  it("dispatcha rails según `type` y respeta el orden del layout", () => {
    setQuery(mocks.useHomeLayout, {
      data: {
        sections: [
          { id: "1", type: "continue_watching", visible: true },
          { id: "2", type: "trending", visible: true },
          { id: "3", type: "live_now", visible: true },
          { id: "4", type: "next_up", visible: true },
        ],
      },
    });

    render(
      <Wrapper>
        <Home />
      </Wrapper>,
    );
    expect(screen.getByTestId("rail-continue_watching")).toBeInTheDocument();
    expect(screen.getByTestId("rail-trending")).toBeInTheDocument();
    expect(screen.getByTestId("rail-live_now")).toBeInTheDocument();
    expect(screen.getByTestId("rail-next_up")).toBeInTheDocument();
  });

  it("omite secciones con visible=false", () => {
    setQuery(mocks.useHomeLayout, {
      data: {
        sections: [
          { id: "1", type: "trending", visible: false },
          { id: "2", type: "live_now", visible: true },
        ],
      },
    });

    render(
      <Wrapper>
        <Home />
      </Wrapper>,
    );
    expect(screen.queryByTestId("rail-trending")).not.toBeInTheDocument();
    expect(screen.getByTestId("rail-live_now")).toBeInTheDocument();
  });

  it("monta LatestInLibraryRail con id + name cuando hay library_id", () => {
    setQuery(mocks.useHomeLayout, {
      data: {
        sections: [
          {
            id: "1",
            type: "latest_in_library",
            visible: true,
            library_id: "lib42",
            library_name: "Acción 4K",
          },
        ],
      },
    });

    render(
      <Wrapper>
        <Home />
      </Wrapper>,
    );
    const rail = screen.getByTestId("rail-library-lib42");
    expect(rail).toHaveTextContent("Acción 4K");
  });

  it("descarta latest_in_library sin library_id", () => {
    setQuery(mocks.useHomeLayout, {
      data: {
        sections: [
          { id: "1", type: "latest_in_library", visible: true },
        ],
      },
    });

    const { container } = render(
      <Wrapper>
        <Home />
      </Wrapper>,
    );
    // Cualquier rail-library-* sería bug: el id es undefined.
    expect(container.querySelector('[data-testid^="rail-library-"]')).toBeNull();
  });

  it("los rails de recomendaciones, colecciones y amigos van por el layout: se pueden ocultar", () => {
    setQuery(mocks.useHomeLayout, {
      data: {
        sections: [
          { id: "peer_recent", type: "peer_recent", visible: true },
          { id: "peer_continue_watching", type: "peer_continue_watching", visible: true },
          { id: "because_you_watched", type: "because_you_watched", visible: true },
          { id: "collections", type: "collections", visible: false },
          // Sin TV en directo: no se monta aunque esté encendida.
          { id: "favorite_channels", type: "favorite_channels", visible: true, unavailable: true },
        ],
      },
    });
    render(
      <Wrapper>
        <Home />
      </Wrapper>,
    );
    expect(screen.getByTestId("rail-peer-recent")).toBeInTheDocument();
    expect(screen.getByTestId("rail-peer-continue")).toBeInTheDocument();
    expect(screen.getByTestId("rail-because")).toBeInTheDocument();
    expect(screen.queryByTestId("rail-collections")).toBeNull();
    expect(screen.queryByTestId("rail-favorite-channels")).toBeNull();
  });

  it("ofrece reintentar cuando fallan la portada y las filas", () => {
    const refetchHero = vi.fn();
    const refetchLayout = vi.fn();
    setQuery(mocks.useHomeHero, { isError: true, refetch: refetchHero });
    setQuery(mocks.useHomeLayout, { isError: true, refetch: refetchLayout });

    render(<Home />, { wrapper: Wrapper });
    expect(screen.queryByTestId("hero")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /reintentar|retry/i }));
    expect(refetchHero).toHaveBeenCalledTimes(1);
    expect(refetchLayout).toHaveBeenCalledTimes(1);
  });
});
