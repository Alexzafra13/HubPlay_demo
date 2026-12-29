import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { TrashSection } from "./TrashSection";

const { mutate, trash } = vi.hoisted(() => ({
  mutate: vi.fn(),
  trash: { data: undefined as unknown },
}));
vi.mock("@/api/hooks", () => ({
  useTrash: () => trash,
  useRestoreFromTrash: () => ({ mutate, isPending: false, isError: false }),
}));

describe("TrashSection", () => {
  beforeEach(() => mutate.mockClear());

  it("no sale con la papelera vacía", () => {
    trash.data = [];
    const { container } = render(<TrashSection />);
    expect(container).toBeEmptyDOMElement();
  });

  it("recupera la película elegida", () => {
    trash.data = [
      { id: "1-m1", item_id: "m1", title: "Dune", path: "/m/Dune.mkv", size: 4, deleted_at: "2026-12-29T10:00:00Z", purge_at: "2027-01-28T10:00:00Z" },
    ];
    render(<TrashSection />);
    expect(screen.getByText("Dune")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button"));
    expect(mutate).toHaveBeenCalledWith("1-m1");
  });
});
