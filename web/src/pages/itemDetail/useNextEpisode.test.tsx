import { describe, it, expect, vi, beforeEach } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";

vi.mock("@/api/client", () => ({ api: { getItemChildren: vi.fn() } }));

import { api } from "@/api/client";
import type { ItemDetail } from "@/api/types";
import { useNextEpisode } from "./useNextEpisode";

const season = (id: string, season_number: number) => ({ id, type: "season", season_number });
const ep = (id: string, episode_number: number) => ({ id, type: "episode", episode_number });
const children: Record<string, unknown[]> = {
  serie: [season("t10", 10), season("t0", 0), season("t2", 2), season("t1", 1)],
  t0: [ep("especial", 1)],
  t1: [ep("t1e2", 2), ep("t1e1", 1)],
  t2: [ep("t2e2", 2), ep("t2e1", 1)],
  t10: [ep("t10e1", 1)],
};

function next(id: string, parent_id: string) {
  const playing = { id, parent_id, series_id: "serie", type: "episode" } as ItemDetail;
  const client = new QueryClient();
  const wrapper = ({ children: c }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{c}</QueryClientProvider>
  );
  return { client, ...renderHook(() => useNextEpisode(playing), { wrapper }) };
}

beforeEach(() => {
  vi.mocked(api.getItemChildren).mockReset().mockImplementation(async (id) => children[id] as never);
});

describe("useNextEpisode", () => {
  it("el siguiente de la temporada, sin pedir las demás", async () => {
    const { result } = next("t1e1", "t1");
    await waitFor(() => expect(result.current?.id).toBe("t1e2"));
    expect(api.getItemChildren).toHaveBeenCalledTimes(1);
  });

  it("en el último, el primero de la temporada siguiente", async () => {
    const { result } = next("t1e2", "t1");
    await waitFor(() => expect(result.current?.id).toBe("t2e1"));
  });

  it.each([
    ["el último de la serie", "t10e1", "t10"],
    ["el último especial", "especial", "t0"],
  ])("nada después de %s", async (_, id, parent) => {
    const { result, client } = next(id, parent);
    await waitFor(() => expect(api.getItemChildren).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(client.isFetching()).toBe(0));
    expect(result.current).toBeUndefined();
  });
});
