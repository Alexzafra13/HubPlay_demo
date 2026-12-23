import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import "@/i18n";
import type { User } from "@/api/types";

const apiMock = vi.hoisted(() => ({
  getAllLibraries: vi.fn(),
  getUserLibraryAccess: vi.fn(),
  setUserLibraryAccess: vi.fn(),
}));
vi.mock("@/api/client", () => ({ api: apiMock }));

import { queryKeys } from "@/api/queryKeys";
import { LibraryAccessDialog } from "./LibraryAccessDialog";

const user = { id: "u1", username: "ana" } as User;

describe("LibraryAccessDialog", () => {
  it("parte de lo que dice el servidor, no de lo que había en caché", async () => {
    apiMock.getAllLibraries.mockResolvedValue([
      { id: "a", name: "Pelis", content_type: "movies" },
      { id: "b", name: "Series", content_type: "shows" },
    ]);
    apiMock.getUserLibraryAccess.mockResolvedValue({ owner_id: "u1", library_ids: ["a", "b"], is_inherited: false });
    apiMock.setUserLibraryAccess.mockResolvedValue(undefined);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(queryKeys.userLibraryAccess("u1"), { owner_id: "u1", library_ids: ["a"], is_inherited: false });
    render(
      <QueryClientProvider client={client}>
        <LibraryAccessDialog user={user} users={[user]} onClose={() => {}} />
      </QueryClientProvider>,
    );

    await waitFor(() => expect(screen.getAllByRole("checkbox")).toHaveLength(2));
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(apiMock.setUserLibraryAccess).toHaveBeenCalled());
    expect(apiMock.setUserLibraryAccess.mock.calls[0][1]).toEqual(["a", "b"]);
  });
});
