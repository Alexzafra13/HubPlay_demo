import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import "@/i18n";

import { Pager, ShowMore } from "./ListPaging";

describe("Pager", () => {
  it("shows the range and page count, and moves by one page", () => {
    const onPage = vi.fn();
    render(<Pager offset={25} pageSize={25} total={140} onPage={onPage} />);
    expect(screen.getByText(/26–50/)).toBeInTheDocument();
    expect(screen.getByText(/2\D+6/)).toBeInTheDocument(); // "Página 2 de 6"
    fireEvent.click(screen.getByRole("button", { name: /siguiente|next/i }));
    expect(onPage).toHaveBeenCalledWith(50);
    fireEvent.click(screen.getByRole("button", { name: /anterior|previous/i }));
    expect(onPage).toHaveBeenCalledWith(0);
  });

  it("hides page buttons when everything fits on one page", () => {
    render(<Pager offset={0} pageSize={25} total={7} onPage={() => {}} />);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});

describe("ShowMore", () => {
  it("offers at most the remaining rows", () => {
    const onMore = vi.fn();
    render(<ShowMore shown={60} total={70} step={60} onMore={onMore} />);
    fireEvent.click(screen.getByRole("button", { name: /10/ }));
    expect(onMore).toHaveBeenCalled();
  });

  it("has no button once everything is shown", () => {
    render(<ShowMore shown={70} total={70} step={60} onMore={() => {}} />);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
