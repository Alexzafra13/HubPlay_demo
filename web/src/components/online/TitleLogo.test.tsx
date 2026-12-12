import { describe, it, expect } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { TitleLogo } from "./TitleLogo";

describe("TitleLogo", () => {
  it("muestra el título en texto hasta que el logo carga", () => {
    const { container } = render(<TitleLogo logoUrl="/logo.png" title="Peli" />);
    expect(screen.getByRole("heading", { name: "Peli" })).toBeInTheDocument();
    fireEvent.load(container.querySelector("img")!);
    expect(screen.queryByRole("heading")).toBeNull();
    expect(screen.getByRole("img", { name: "Peli" })).toBeVisible();
  });

  it("si el logo falla se queda el texto", () => {
    const { container } = render(<TitleLogo logoUrl="/logo.png" title="Peli" />);
    fireEvent.error(container.querySelector("img")!);
    expect(container.querySelector("img")).toBeNull();
    expect(screen.getByRole("heading", { name: "Peli" })).toBeInTheDocument();
  });
});
