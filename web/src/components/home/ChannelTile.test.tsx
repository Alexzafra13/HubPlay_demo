import { beforeEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { __resetLogoFailureCache } from "@/components/livetv/logoFailureCache";
import { ChannelTile } from "./ChannelTile";

const imgs = (c: HTMLElement) => Array.from(c.querySelectorAll("img"));

function load(img: HTMLImageElement, w: number, h: number) {
  Object.defineProperty(img, "naturalWidth", { value: w, configurable: true });
  Object.defineProperty(img, "naturalHeight", { value: h, configurable: true });
  fireEvent.load(img);
}

describe("ChannelTile", () => {
  beforeEach(__resetLogoFailureCache);

  it("un logo cuadrado se ve entero, sin recortar", () => {
    const { container } = render(<ChannelTile name="La 1" logoUrl="/l/1" color="#0d9488" />);
    const [logo] = imgs(container);
    load(logo, 300, 300);
    expect(logo.className).toContain("object-contain");
    expect(screen.queryByText("La 1")).not.toBeInTheDocument();
  });

  it("sin logo, o si falla, pone el nombre", () => {
    const { container } = render(<ChannelTile name="Canal Sur" logoUrl="/l/roto" color="#0d9488" />);
    fireEvent.error(imgs(container)[0]);
    expect(screen.getByText("Canal Sur")).toBeInTheDocument();
  });

  it("la foto del programa llena la tarjeta, y si en realidad es un logo se descarta", () => {
    const { container, rerender } = render(
      <ChannelTile name="La 1" logoUrl="/l/1" color="#0d9488" programImage="/p/1" />,
    );
    load(imgs(container)[0], 640, 360);
    expect(imgs(container).map((i) => i.getAttribute("src"))).toEqual(["/p/1", "/l/1"]);
    rerender(<ChannelTile name="La 1" logoUrl="/l/1" color="#0d9488" programImage="/p/2" />);
    const next = imgs(container)[0];
    Object.defineProperty(next, "naturalWidth", { value: 200, configurable: true });
    Object.defineProperty(next, "naturalHeight", { value: 200, configurable: true });
    fireEvent.load(next);
    expect(imgs(container).map((i) => i.getAttribute("src"))).toEqual(["/l/1"]);
  });
});
