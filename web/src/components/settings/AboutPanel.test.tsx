import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import en from "@/i18n/locales/en.json";
import es from "@/i18n/locales/es.json";
import { AboutPanel } from "./AboutPanel";

describe("AboutPanel", () => {
  it("muestra el aviso de TMDb que piden sus términos", () => {
    render(<AboutPanel />);
    expect(screen.getByText(/settings\.about\.tmdbNotice/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "themoviedb.org" })).toHaveAttribute("href", "https://www.themoviedb.org");
    expect(en.settings.about.tmdbNotice).toBe("This product uses the TMDB API but is not endorsed or certified by TMDB.");
    expect(es.settings.about.tmdbNotice).toContain("no está respaldado ni certificado por TMDB");
  });
});
