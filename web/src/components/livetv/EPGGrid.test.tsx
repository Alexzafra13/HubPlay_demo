import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, screen } from "@testing-library/react";
import { mockGuide, renderWithQueries as render } from "@/test/guide";
import { EPGGrid } from "./EPGGrid";
import { useGuideFocus } from "./guideFocus";
import { DESKTOP_LAYOUT } from "./epgLayout";
import type { Channel, EPGProgram } from "@/api/types";

// ─── Fixtures ───────────────────────────────────────────────────────────────
//
// Anchor the clock at 12:00 local so the now-line falls in the middle of
// the 24 h window (0..24 h from midnight local). With PX_PER_HOUR = 160
// the now-line sits around 12 * 160 = 1920 px from the timeline origin.

const NOW = new Date("2026-04-24T12:00:00").getTime();

function channel(
  id: string,
  overrides: Partial<Channel> = {},
): Channel {
  return {
    id,
    library_id: "lib1",
    name: id.toUpperCase(),
    number: 1,
    group: null,
    group_name: null,
    category: "general",
    logo_initials: id.slice(0, 2).toUpperCase(),
    logo_bg: "#111",
    logo_fg: "#fff",
    logo_url: null,
    stream_url: `http://stream/${id}`,
    language: "",
    country: "",
    is_active: true,
    ...overrides,
  };
}

/**
 * startOffsetMin is relative to NOW; durationMin is the programme length
 * in minutes. Returns an EPGProgram positioned accordingly.
 */
function program(
  id: string,
  startOffsetMin: number,
  durationMin: number,
  overrides: Partial<EPGProgram> = {},
): EPGProgram {
  const start = new Date(NOW + startOffsetMin * 60_000);
  const end = new Date(start.getTime() + durationMin * 60_000);
  return {
    id,
    channel_id: "c1",
    title: `Program ${id}`,
    description: "",
    category: "",
    icon_url: "",
    start_time: start.toISOString(),
    end_time: end.toISOString(),
    ...overrides,
  };
}

describe("EPGGrid", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(NOW);
    mockGuide();
    // jsdom no mide: una pantalla de 10 filas.
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(10 * DESKTOP_LAYOUT.rowHeight);
  });
  afterEach(() => {
    // La petición de guía a medias se junta por módulo: que no pase al siguiente test.
    vi.runOnlyPendingTimers();
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it("renders 24 hour columns in the ruler", () => {
    const { container } = render(
      <EPGGrid
        channels={[channel("c1")]}
        scheduleByChannel={{}}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
      />,
    );
    const hourCells = container.querySelectorAll(
      '[role="columnheader"]',
    );
    // 1 corner ("Canal") + 24 hour labels.
    expect(hourCells.length).toBe(25);
  });

  it("renders a row per channel with its name visible", () => {
    const { container } = render(
      <EPGGrid
        channels={[channel("a"), channel("b"), channel("c")]}
        scheduleByChannel={{}}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
      />,
    );
    // Channel names appear twice per row (logo aria-label + visible div);
    // a count is the stable assertion.
    expect(screen.getAllByText("A").length).toBeGreaterThan(0);
    expect(screen.getAllByText("B").length).toBeGreaterThan(0);
    expect(screen.getAllByText("C").length).toBeGreaterThan(0);
    // The sticky-cell button is rendered with role="gridcell"; one per
    // channel row (3 rows → 3 gridcells with aria-pressed).
    expect(
      container.querySelectorAll("button[aria-pressed]"),
    ).toHaveLength(3);
  });

  it("shows the empty state when channels is empty", () => {
    render(
      <EPGGrid
        channels={[]}
        scheduleByChannel={{}}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
      />,
    );
    expect(
      screen.getByText(/No hay canales disponibles/i),
    ).toBeInTheDocument();
  });

  it("programmes inside the window render, ones outside do not", () => {
    // windowStart = today 00:00 local, windowEnd = tomorrow 00:00 local.
    // At NOW = 12:00, a programme 13 h in the past started at -1:00 yesterday
    // (end at 00:00 today) — end <= windowStart → skipped.
    // A programme 20 h in the future also sits inside the 24h window.
    const visible = program("p-in", 0, 30); // now..now+30min
    const past = program("p-past", -13 * 60, 30); // yesterday 23:00..23:30
    const future = program("p-future", 20 * 60, 30); // tomorrow 08:00..08:30

    render(
      <EPGGrid
        channels={[channel("c1")]}
        scheduleByChannel={{ c1: [visible, past, future] }}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
      />,
    );

    expect(screen.getByText("Program p-in")).toBeInTheDocument();
    expect(screen.queryByText("Program p-past")).toBeNull();
    // "p-future" at 08:00 tomorrow falls OUTSIDE windowEnd (24 h from
    // today's midnight = tomorrow 00:00), so it should not render either.
    expect(screen.queryByText("Program p-future")).toBeNull();
  });

  it("renders the 'no guide' placeholder on a row with zero programmes", () => {
    render(
      <EPGGrid
        channels={[channel("c1")]}
        scheduleByChannel={{ c1: [] }}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
      />,
    );
    expect(screen.getByText(/Sin guía disponible/i)).toBeInTheDocument();
  });

  it("clicking a programme cell calls onSelectChannel with its channel", () => {
    // Back-compat path: when onSelectProgram is omitted, the legacy
    // "click anywhere → play channel" UX is preserved.
    const onSelect = vi.fn();
    const ch = channel("c1");
    const live = program("p1", -5, 60, { title: "Telediario" });

    render(
      <EPGGrid
        channels={[ch]}
        scheduleByChannel={{ c1: [live] }}
        onSelectChannel={onSelect}
        autoScrollToNow={false}
      />,
    );
    fireEvent.click(
      screen.getByRole("button", {
        name: /Telediario en C1/,
      }),
    );
    expect(onSelect.mock.calls[0][0]).toBe(ch);
  });

  it("clicking a programme cell prefers onSelectProgram when provided", () => {
    // New path: when both handlers are provided, the programme cell
    // surfaces the programme detail (modal entry) and the sticky
    // channel cell stays as the direct-play affordance.
    const onSelectChannel = vi.fn();
    const onSelectProgram = vi.fn();
    const ch = channel("c1");
    const live = program("p1", -5, 60, { title: "Telediario" });

    render(
      <EPGGrid
        channels={[ch]}
        scheduleByChannel={{ c1: [live] }}
        onSelectChannel={onSelectChannel}
        onSelectProgram={onSelectProgram}
        autoScrollToNow={false}
      />,
    );
    fireEvent.click(
      screen.getByRole("button", {
        name: /Telediario en C1/,
      }),
    );
    expect(onSelectProgram).toHaveBeenCalledTimes(1);
    expect(onSelectProgram).toHaveBeenCalledWith(ch, live);
    // Channel callback NOT fired — the modal will fire it on its
    // own "Ver canal ahora" path.
    expect(onSelectChannel).not.toHaveBeenCalled();
  });

  it("with onSelectProgram set, the sticky channel cell still plays directly", () => {
    // Verifies the affordance split: sticky cell = direct play,
    // programme cell = detail modal.
    const onSelectChannel = vi.fn();
    const onSelectProgram = vi.fn();
    const ch = channel("c1");
    const { container } = render(
      <EPGGrid
        channels={[ch]}
        scheduleByChannel={{}}
        onSelectChannel={onSelectChannel}
        onSelectProgram={onSelectProgram}
        autoScrollToNow={false}
      />,
    );
    const stickyCell = container.querySelector(
      'button[aria-pressed="false"]',
    ) as HTMLButtonElement;
    fireEvent.click(stickyCell);
    expect(onSelectChannel.mock.calls[0][0]).toBe(ch);
    expect(onSelectProgram).not.toHaveBeenCalled();
  });

  it("clicking the sticky channel cell also calls onSelectChannel", () => {
    const onSelect = vi.fn();
    const ch = channel("c1");
    const { container } = render(
      <EPGGrid
        channels={[ch]}
        scheduleByChannel={{}}
        onSelectChannel={onSelect}
        autoScrollToNow={false}
      />,
    );
    // The sticky channel cell is a <button> (with role=gridcell overriding
    // the implicit button role). It is the one that carries aria-pressed.
    const chButton = container.querySelector<HTMLButtonElement>(
      "button[aria-pressed]",
    );
    expect(chButton).not.toBeNull();
    fireEvent.click(chButton!);
    expect(onSelect.mock.calls[0][0]).toBe(ch);
  });

  it("activeChannelId sets aria-pressed=true on that row's sticky cell", () => {
    const { container } = render(
      <EPGGrid
        channels={[channel("a"), channel("b")]}
        scheduleByChannel={{}}
        onSelectChannel={vi.fn()}
        activeChannelId="b"
        autoScrollToNow={false}
      />,
    );
    const pressed = container.querySelectorAll(
      'button[aria-pressed="true"]',
    );
    expect(pressed).toHaveLength(1);
    expect(pressed[0]).toHaveTextContent("B");
  });

  it("renders the 'Ahora · HH:MM' button with the current local time", () => {
    render(
      <EPGGrid
        channels={[]}
        scheduleByChannel={{}}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
      />,
    );
    // NOW is 12:00 local by construction.
    expect(screen.getByRole("button", { name: /Ahora · 12:00/ })).toBeInTheDocument();
  });

  it("auto-scrolls to ~now on first render and does NOT re-scroll on re-tick", () => {
    const scrollToSpy = vi.fn();
    // Stub HTMLDivElement.scrollTo before render so the ref picks it up.
    const original = HTMLElement.prototype.scrollTo;
    HTMLElement.prototype.scrollTo = scrollToSpy;

    try {
      render(
        <EPGGrid
          channels={[channel("c1")]}
          scheduleByChannel={{}}
          onSelectChannel={vi.fn()}
          autoScrollToNow
        />,
      );

      expect(scrollToSpy).toHaveBeenCalledTimes(1);
      const [firstCall] = scrollToSpy.mock.calls;
      expect(firstCall[0]).toMatchObject({ behavior: "auto" });
      expect(firstCall[0].left).toBeGreaterThan(0);

      // Advance 30 s — useNowTick fires, now changes, the auto-scroll effect
      // re-runs but hasScrolledRef gates it. scrollTo must not be called again.
      vi.advanceTimersByTime(30_000);
      expect(scrollToSpy).toHaveBeenCalledTimes(1);
    } finally {
      HTMLElement.prototype.scrollTo = original;
    }
  });

  it("clicking 'Ahora' button smooth-scrolls to now", () => {
    const scrollToSpy = vi.fn();
    const original = HTMLElement.prototype.scrollTo;
    HTMLElement.prototype.scrollTo = scrollToSpy;
    try {
      render(
        <EPGGrid
          channels={[channel("c1")]}
          scheduleByChannel={{}}
          onSelectChannel={vi.fn()}
          autoScrollToNow={false}
        />,
      );
      fireEvent.click(screen.getByRole("button", { name: /Ahora · 12:00/ }));
      expect(scrollToSpy).toHaveBeenCalledTimes(1);
      expect(scrollToSpy.mock.calls[0][0]).toMatchObject({
        behavior: "smooth",
      });
      expect(scrollToSpy.mock.calls[0][0].left).toBeGreaterThan(0);
    } finally {
      HTMLElement.prototype.scrollTo = original;
    }
  });

  it("autoScrollToNow=false: does not invoke scrollTo on first render", () => {
    const scrollToSpy = vi.fn();
    const original = HTMLElement.prototype.scrollTo;
    HTMLElement.prototype.scrollTo = scrollToSpy;
    try {
      render(
        <EPGGrid
          channels={[channel("c1")]}
          scheduleByChannel={{}}
          onSelectChannel={vi.fn()}
          autoScrollToNow={false}
        />,
      );
      expect(scrollToSpy).not.toHaveBeenCalled();
    } finally {
      HTMLElement.prototype.scrollTo = original;
    }
  });

  it("pasar el ratón por un programa lo lleva a la ficha sin avisar al padre", () => {
    useGuideFocus.setState({ hovered: null, pinned: null });
    const onSelectChannel = vi.fn();
    const ch = channel("c1");
    const live = program("p1", -5, 60, { title: "Telediario" });
    render(
      <EPGGrid channels={[ch]} scheduleByChannel={{ c1: [live] }} onSelectChannel={onSelectChannel} autoScrollToNow={false} />,
    );
    fireEvent.pointerOver(screen.getByRole("button", { name: /Telediario en C1/ }), { pointerType: "mouse" });
    expect(useGuideFocus.getState().hovered).toEqual({ channel: ch, program: live });
    expect(onSelectChannel).not.toHaveBeenCalled();
  });

  it("las flechas mueven el foco entre programas y vuelven al canal", () => {
    const ch = channel("c1");
    const a = program("pa", -5, 30, { title: "Uno" });
    const b = program("pb", 25, 30, { title: "Dos" });
    render(<EPGGrid channels={[ch]} scheduleByChannel={{ c1: [a, b] }} onSelectChannel={vi.fn()} autoScrollToNow={false} />);
    const first = screen.getByRole("button", { name: /Uno en C1/ });
    first.focus();
    fireEvent.keyDown(first, { key: "ArrowRight" });
    expect(document.activeElement).toBe(screen.getByRole("button", { name: /Dos en C1/ }));
    fireEvent.keyDown(document.activeElement!, { key: "ArrowLeft" });
    fireEvent.keyDown(document.activeElement!, { key: "ArrowLeft" });
    expect(document.activeElement).toHaveAttribute("data-channel");
  });

  it("la flecha abajo va al programa del canal siguiente a esa hora", () => {
    const c1 = channel("c1");
    const c2 = channel("c2", { number: 2 });
    const p1 = program("p1", -5, 60, { title: "Arriba" });
    const early = program("p2a", -60, 50, { title: "Antes", channel_id: "c2" });
    const p2 = program("p2", -10, 30, { title: "Abajo", channel_id: "c2" });
    render(
      <EPGGrid
        channels={[c1, c2]}
        scheduleByChannel={{ c1: [p1], c2: [early, p2] }}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
      />,
    );
    const top = screen.getByRole("button", { name: /Arriba en C1/ });
    top.focus();
    fireEvent.keyDown(top, { key: "ArrowDown" });
    expect(document.activeElement).toBe(screen.getByRole("button", { name: /Abajo en C2/ }));
  });

  it("el filtro de categoría está en la barra y avisa al cambiar", () => {
    const onCategoryChange = vi.fn();
    const counts = { all: 3, sports: 2, news: 1 } as Record<string, number>;
    render(
      <EPGGrid
        channels={[channel("c1")]}
        scheduleByChannel={{}}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
        category="all"
        counts={counts as never}
        onCategoryChange={onCategoryChange}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: /categorías|categories/i }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /Deportes|Sports/ }));
    expect(onCategoryChange).toHaveBeenCalledWith("sports");
  });

  it("el título se pega al borde visible solo en la celda que lo cruza", () => {
    const ch = channel("c1");
    const { container } = render(
      <EPGGrid
        channels={[ch]}
        scheduleByChannel={{ c1: [program("p1", -90, 120), program("p2", 30, 60)] }}
        onSelectChannel={vi.fn()}
        autoScrollToNow={false}
      />,
    );
    const scroller = container.querySelector<HTMLElement>("[role=grid] .overflow-auto")!;
    const cellOf = (title: string) => screen.getByText(title).closest<HTMLElement>("[data-cell]")!;
    // Borde izquierdo a las 11:30: p1 (10:30-12:30) lo cruza, p2 no.
    scroller.scrollLeft = 11.5 * DESKTOP_LAYOUT.pxPerHour;
    fireEvent.scroll(scroller);
    expect(cellOf("Program p1")).toHaveAttribute("data-stick");
    expect(cellOf("Program p2")).not.toHaveAttribute("data-stick");
    const label = screen.getByText("Program p1").parentElement!;
    // Sticky condicionado a data-stick y con el ancho del texto.
    expect(label.className).toContain("[[data-stick]>&]:sticky");
    expect(label).toHaveClass("w-fit");
    expect(label.className.split(" ")).not.toContain("sticky");
    expect(parseFloat(label.style.left)).toBeGreaterThan(0);
    // overflow-clip y no hidden: hidden anularía el sticky.
    expect(label.parentElement).toHaveClass("overflow-clip");
  });

  it("en el móvil \"Ahora\" flota solo si la hora actual no se ve, y vuelve a ella", () => {
    const realMM = window.matchMedia;
    // Pantalla de móvil: el layout compacto.
    window.matchMedia = ((q: string) => ({
      matches: q.includes("639px"),
      media: q,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    })) as typeof window.matchMedia;
    try {
      const { container } = render(
        <EPGGrid channels={[channel("c1")]} scheduleByChannel={{ c1: [program("p1", -30, 60)] }} onSelectChannel={vi.fn()} autoScrollToNow={false} />,
      );
      const scroller = container.querySelector<HTMLElement>("[role=grid] .overflow-auto")!;
      Object.defineProperty(scroller, "clientWidth", { configurable: true, value: 390 });
      const pill = () => screen.queryByRole("button", { name: /^Ahora · 12:00$/ });
      // A las 00:00 del día: las 12:00 quedan fuera.
      scroller.scrollLeft = 0;
      fireEvent.scroll(scroller);
      expect(pill()).toBeInTheDocument();
      // Con las 12:00 a la vista, desaparece.
      scroller.scrollLeft = 12 * 220 - 100;
      fireEvent.scroll(scroller);
      expect(pill()).not.toBeInTheDocument();
    } finally {
      window.matchMedia = realMM;
    }
  });

  it("pide la guía solo de las filas a la vista, y de otras al bajar o cambiar de día", async () => {
    const requests = mockGuide();
    const channels = Array.from({ length: 4000 }, (_, i) => channel(`c${i}`));
    const { container } = render(<EPGGrid channels={channels} scheduleByChannel={{}} onSelectChannel={vi.fn()} autoScrollToNow={false} />);
    // Dos vueltas: la primera cambia lo que se ve y la segunda lo pide.
    const settle = async () => {
      await act(() => vi.advanceTimersByTimeAsync(300));
      await act(() => vi.advanceTimersByTimeAsync(10));
    };
    await settle();
    const asked = () => {
      const calls = requests.mock.calls.splice(0);
      return { ids: [...new Set(calls.flatMap(([ids]) => ids))], days: new Set(calls.map(([, from]) => new Date(from).getDate())) };
    };
    const first = asked();
    expect(first.ids).toEqual(channels.slice(0, 20).map((c) => c.id));
    expect([...first.days]).not.toContain(25);

    const scroller = container.querySelector<HTMLElement>(".overflow-auto")!;
    scroller.scrollTop = 2000 * DESKTOP_LAYOUT.rowHeight;
    fireEvent.scroll(scroller);
    await settle();
    expect(asked().ids).toEqual(channels.slice(2000, 2020).map((c) => c.id));

    fireEvent.click(screen.getByRole("radio", { name: /Mañana|Tomorrow/ }));
    await settle();
    expect([...asked().days]).toContain(25);
  });

  it("mientras llega la guía no dice que el canal no tiene", async () => {
    mockGuide({ without: ["c1"] });
    render(<EPGGrid channels={[channel("c1")]} scheduleByChannel={{}} onSelectChannel={vi.fn()} autoScrollToNow={false} />);
    expect(screen.queryByText(/Sin guía|No guide/i)).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(300));
    expect(screen.getByText(/Sin guía|No guide/i)).toBeInTheDocument();
  });
});
