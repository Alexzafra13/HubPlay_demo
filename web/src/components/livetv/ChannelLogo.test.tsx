import { describe, it, expect, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ChannelLogo } from "./ChannelLogo";

function loadImg(container: HTMLElement, w: number, h: number) {
  const img = container.querySelector("img")!;
  Object.defineProperty(img, "naturalWidth", { value: w });
  Object.defineProperty(img, "naturalHeight", { value: h });
  fireEvent.load(img);
  return img;
}

describe("ChannelLogo", () => {
  it("con el logo cargado no asoma el color de las iniciales y un logo cuadrado llena el hueco", () => {
    const onLogo = vi.fn();
    const { container } = render(
      <ChannelLogo logoUrl="/logo/sq.png" initials="L1" bg="#ff0000" fg="#fff" name="La 1" onLogo={onLogo} />,
    );
    const box = screen.getByLabelText("La 1");
    expect(box.style.backgroundColor).toBe("rgb(255, 0, 0)");
    const img = loadImg(container, 200, 200);
    expect(box.style.backgroundColor).not.toBe("rgb(255, 0, 0)");
    expect(screen.queryByText("L1")).not.toBeInTheDocument();
    expect(img.className).toContain("object-cover");
    expect(onLogo).toHaveBeenCalledWith(expect.objectContaining({ square: true }));
  });

  it("un logo apaisado se encaja sin recortar", () => {
    const { container } = render(
      <ChannelLogo logoUrl="/logo/wide.png" initials="BC" bg="#00f" fg="#fff" name="BOM Cine" />,
    );
    expect(loadImg(container, 400, 120).className).toContain("object-contain");
  });

  it("si el logo falla quedan las iniciales y avisa", () => {
    const onLogo = vi.fn();
    const { container } = render(
      <ChannelLogo logoUrl="/logo/roto.png" initials="XX" bg="#0f0" fg="#000" name="Roto" onLogo={onLogo} />,
    );
    fireEvent.error(container.querySelector("img")!);
    expect(screen.getByText("XX")).toBeInTheDocument();
    expect(onLogo).toHaveBeenCalledWith(null);
  });
});
