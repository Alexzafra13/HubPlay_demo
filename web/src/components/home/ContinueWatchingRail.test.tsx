import { describe, it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { ContinueWatchingRail } from "./ContinueWatchingRail";

const removeOnline = vi.fn();

vi.mock("@/api/hooks", () => ({
  useContinueWatching: () => ({
    data: [{ id: "m1", name: "Local", type: "movie", user_data: { last_played_at: "2026-12-01T10:00:00Z" } }],
    isLoading: false,
    isError: false,
  }),
  useNextUp: () => ({ data: [], isLoading: false }),
  useMarkPlayed: () => ({ mutate: vi.fn() }),
  useRemoveFromContinueWatching: () => ({ mutate: vi.fn() }),
}));

vi.mock("@/api/hooks/federation", () => ({ usePeerContinueWatching: () => ({ data: undefined }) }));

vi.mock("@/api/hooks/online", () => ({
  useOnlineContinue: () => ({
    data: [{ type: "series", title_id: "tt9", title: "Online", position: 0, duration: 0, updated_at: "2026-12-02T10:00:00Z" }],
  }),
  useDeleteOnlineProgress: () => ({ mutate: removeOnline }),
}));

vi.mock("./LandscapeCard", () => ({
  LandscapeCard: ({ item }: { item: { name: string } }) => <div data-testid="local-card">{item.name}</div>,
}));

describe("ContinueWatchingRail", () => {
  it("mezcla lo local y lo online por fecha y la tarjeta online arranca la ficha", () => {
    render(
      <MemoryRouter>
        <ContinueWatchingRail />
      </MemoryRouter>,
    );
    const online = screen.getByTestId("online-continue-card");
    const local = screen.getByTestId("local-card");
    // Lo online es más reciente: va primero.
    expect(online.compareDocumentPosition(local) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(online).toHaveAttribute("href", "/online/series/tt9?play=1");
    screen.getByRole("button").click();
    expect(removeOnline).toHaveBeenCalledWith({ type: "series", id: "tt9" });
  });
});
