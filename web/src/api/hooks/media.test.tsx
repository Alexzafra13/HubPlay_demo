import { describe, it, expect, vi, afterEach } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { api } from "../client";
import { useInfiniteItems } from "./media";

afterEach(() => vi.restoreAllMocks());

describe("useInfiniteItems", () => {
  // Editar metadatos o imágenes invalida ["items"]; la rejilla de
  // Películas/Series vivía en "items-infinite" y seguía con lo viejo.
  it("se refresca al invalidar [\"items\"]", async () => {
    const getItems = vi
      .spyOn(api, "getItems")
      .mockResolvedValue({ items: [], total: 0 } as never);
    const client = new QueryClient();
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    renderHook(() => useInfiniteItems({ type: "movie" }), { wrapper });
    await waitFor(() => expect(getItems).toHaveBeenCalledTimes(1));

    await client.invalidateQueries({ queryKey: ["items"] });

    expect(getItems).toHaveBeenCalledTimes(2);
  });
});
