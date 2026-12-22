import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import { MutationError } from "./MutationError";

describe("MutationError", () => {
  it("enseña el fallo de la última acción, no uno anterior ya superado", () => {
    const failed = { error: new Error("sin permiso"), submittedAt: 1 };
    const { rerender } = render(<MutationError of={[failed, { error: null, submittedAt: 0 }]} />);
    expect(screen.getByRole("alert")).toHaveTextContent("sin permiso");

    rerender(<MutationError of={[failed, { error: null, submittedAt: 2 }]} />);
    expect(screen.queryByRole("alert")).toBeNull();
  });
});
