import { afterEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen } from "@testing-library/react";
import { mockGuide, renderWithQueries as render } from "@/test/guide";
import type { Channel, EPGProgram } from "@/api/types";
import { GuidePreview } from "./GuidePreview";
import { useGuideFocus } from "./guideFocus";

const ch = (id: string, name: string) =>
  ({ id, name, number: 1, logo_initials: "X", logo_bg: "#111", logo_fg: "#fff", stream_url: "" }) as Channel;
const prog = (title: string, fromMin: number, durMin: number) => {
  const s = Date.now() + fromMin * 60_000;
  return { id: title, title, description: `${title} sinopsis`, start_time: new Date(s).toISOString(), end_time: new Date(s + durMin * 60_000).toISOString() } as EPGProgram;
};

afterEach(() => useGuideFocus.setState({ hovered: null, pinned: null }));

function setup() {
  const onPlay = vi.fn();
  const a = ch("a", "Uno");
  render(
    <GuidePreview
      fallback={{ channel: a, program: prog("Telediario", -10, 60) }}
      allowVideo={false}
      onPlay={onPlay}
      isFavorite={() => false}
      onToggleFavorite={vi.fn()}
    />,
  );
  return { onPlay, a };
}

describe("GuidePreview", () => {
  it("sin nada señalado enseña el programa por defecto, en directo", () => {
    setup();
    expect(screen.getByRole("heading", { name: "Telediario" })).toBeInTheDocument();
    expect(screen.getByText(/en directo|live/i)).toBeInTheDocument();
  });

  it("lo señalado manda sobre lo elegido, y al salir vuelve a lo elegido", () => {
    setup();
    const b = ch("b", "Dos");
    act(() => useGuideFocus.getState().pin({ channel: b, program: prog("Cine", 30, 90) }));
    expect(screen.getByRole("heading", { name: "Cine" })).toBeInTheDocument();
    expect(screen.getByText(/empieza en|starts in/i)).toBeInTheDocument();
    act(() => useGuideFocus.getState().hover({ channel: b, program: prog("Noticias", -60, 30) }));
    expect(screen.getByRole("heading", { name: "Noticias" })).toBeInTheDocument();
    act(() => useGuideFocus.getState().hover(null));
    expect(screen.getByRole("heading", { name: "Cine" })).toBeInTheDocument();
  });

  it("Ver ahora reproduce el canal de la ficha", () => {
    const { onPlay, a } = setup();
    fireEvent.click(screen.getByRole("button", { name: /ver ahora|watch now/i }));
    expect(onPlay).toHaveBeenCalledWith(a);
  });

  it("de un canal sin programa a mano busca lo que echa ahora", async () => {
    const requests = mockGuide();
    render(
      <GuidePreview
        fallback={{ channel: ch("a", "Uno"), program: null }}
        allowVideo={false}
        onPlay={vi.fn()}
        isFavorite={() => false}
        onToggleFavorite={vi.fn()}
      />,
    );
    expect(await screen.findByRole("heading", { name: /^a a las/ })).toBeInTheDocument();
    requests.mockRestore();
  });
});
