import { act, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { HomeHeroItem } from "@/api/types";
import i18n from "@/i18n";
import { HeroBanner } from "./HeroBanner";

const make = (id: string, over: Partial<HomeHeroItem> = {}): HomeHeroItem => ({
  id,
  type: "movie",
  title: `Título ${id}`,
  library_id: "l",
  poster_url: `/api/v1/images/file/p${id}`,
  backdrop_url: `/api/v1/images/file/b${id}`,
  reason: { kind: "new" },
  ...over,
});

const show = (items: HomeHeroItem[]) => render(<HeroBanner items={items} />, { wrapper: MemoryRouter });

afterEach(() => {
  vi.useRealTimers();
});

describe("HeroBanner", () => {
  it("dice por qué sale sin repetir esos géneros", async () => {
    await i18n.changeLanguage("es");
    show([
      make("1", {
        type: "series",
        genres: ["Crimen", "Drama", "Suspense"],
        reason: { kind: "recommended", genres: ["Crimen", "Drama"] },
      }),
    ]);
    expect(screen.getByText("Porque te gusta Crimen y Drama")).toBeInTheDocument();
    expect(screen.getByText("Suspense")).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Título 1" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Reproducir" })).toHaveAttribute("href", "/series/1?play=1");
  });

  it("avanza sola, para con el ratón encima y se elige por el póster", () => {
    vi.useFakeTimers();
    const { container } = show([make("1"), make("2"), make("3")]);
    const title = () => screen.getByRole("heading").textContent;
    act(() => void vi.advanceTimersByTime(8000));
    expect(title()).toBe("Título 2");
    fireEvent.mouseEnter(container.querySelector("section")!);
    act(() => void vi.advanceTimersByTime(20000));
    expect(title()).toBe("Título 2");
    fireEvent.click(screen.getByRole("button", { name: "Título 1" }));
    expect(title()).toBe("Título 1");
  });

  it("en el móvil enseña los pósteres enteros y no el logo", () => {
    const real = window.matchMedia;
    window.matchMedia = vi.fn().mockReturnValue({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() });
    const { container } = show([make("1", { logo_url: "/logo" }), make("2")]);
    window.matchMedia = real;
    expect(screen.getAllByRole("link", { name: /^Título/ })).toHaveLength(2);
    expect(container.querySelector('img[src="/logo"]')).toBeNull();
    expect(container.querySelector('img[src*="/b1"]')).toBeNull();
  });
});
