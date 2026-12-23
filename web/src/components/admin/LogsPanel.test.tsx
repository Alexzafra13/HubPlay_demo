// LogsPanel — focuses on the pause / un-pause state machine
// because the previous shape (sync ref + useEffect drain) had
// real lint issues that masked subtle bugs. The current shape
// puts the drain in the click handler; this test pins that.
//
// EventSource is mocked so the test owns the message stream.

import { describe, it, expect, beforeEach, afterEach, vi, beforeAll } from "vitest";
import {
  waitFor,
  render,
  screen,
  fireEvent,
  act,
  cleanup,
} from "@testing-library/react";
import i18n from "@/i18n";

class MockEventSource {
  static instances: MockEventSource[] = [];
  url: string;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onmessage: ((ev: MessageEvent<string>) => void) | null = null;
  closed = false;
  constructor(url: string) {
    this.url = url;
    MockEventSource.instances.push(this);
  }
  close() {
    this.closed = true;
  }
  emit(payload: object) {
    this.onmessage?.({ data: JSON.stringify(payload) } as MessageEvent<string>);
  }
}

beforeAll(() => i18n.changeLanguage("es"));

beforeEach(() => {
  MockEventSource.instances = [];
  // @ts-expect-error — replacing the global for the test
  globalThis.EventSource = MockEventSource;
});

afterEach(() => {
  cleanup();
});

import { LogsPanel } from "./LogsPanel";

function emitInfo(message: string) {
  const es = MockEventSource.instances[0];
  act(() => {
    es.emit({
      ts: new Date().toISOString(),
      level: "INFO",
      msg: message,
    });
  });
}

describe("LogsPanel pause / drain", () => {
  it("renders incoming entries while live", () => {
    render(<LogsPanel />);
    emitInfo("hello world");
    expect(screen.getByText("hello world")).toBeInTheDocument();
  });

  it("buffers entries while paused and drains them on un-pause", () => {
    render(<LogsPanel />);
    // Pause first
    fireEvent.click(screen.getByTitle(/pausar/i));

    // Emit two entries while paused — neither should appear yet.
    emitInfo("first while paused");
    emitInfo("second while paused");
    expect(screen.queryByText("first while paused")).toBeNull();
    expect(screen.queryByText("second while paused")).toBeNull();

    // The "N entradas en cola" hint is now visible.
    expect(screen.getByText(/2 entrada/i)).toBeInTheDocument();

    // Un-pause → both entries should land in one frame.
    fireEvent.click(screen.getByTitle(/reanudar/i));
    expect(screen.getByText("first while paused")).toBeInTheDocument();
    expect(screen.getByText("second while paused")).toBeInTheDocument();
  });

  it("clear button wipes the on-screen entries", () => {
    render(<LogsPanel />);
    emitInfo("first");
    emitInfo("second");
    expect(screen.getByText("first")).toBeInTheDocument();
    fireEvent.click(screen.getByTitle(/limpiar/i));
    expect(screen.queryByText("first")).toBeNull();
    expect(screen.queryByText("second")).toBeNull();
  });

  it("toggling INFO/WARN off leaves only ERROR entries visible", () => {
    render(<LogsPanel />);
    emitInfo("info one");
    const es = MockEventSource.instances[0];
    act(() => {
      es.emit({ ts: new Date().toISOString(), level: "WARN", msg: "warn one" });
      es.emit({ ts: new Date().toISOString(), level: "ERROR", msg: "error one" });
    });

    // El nuevo filter UI son toggle buttons por level en vez de un
    // dropdown. Por defecto DEBUG esta off, INFO/WARN/ERROR on. Para
    // dejar "solo ERROR" desactivamos INFO y WARN.
    fireEvent.click(screen.getByRole("button", { name: /^INFO$/i, pressed: true }));
    fireEvent.click(screen.getByRole("button", { name: /^WARN$/i, pressed: true }));

    expect(screen.queryByText("info one")).toBeNull();
    expect(screen.queryByText("warn one")).toBeNull();
    expect(screen.getByText("error one")).toBeInTheDocument();
  });

  it("flips the connected pill when EventSource fires onerror", () => {
    render(<LogsPanel />);
    const es = MockEventSource.instances[0];
    act(() => es.onopen?.());
    expect(screen.getByText(/^en vivo$/i)).toBeInTheDocument();
    act(() => es.onerror?.());
    expect(screen.getByText(/reconectando/i)).toBeInTheDocument();
  });

  // El search box filtra cliente-side substring sobre msg + module
  // + attrs. Es el feature mas pedido del rediseño - pin con un
  // test para que no se rompa silenciosamente.
  it("search filters entries by substring over message + attrs", () => {
    render(<LogsPanel />);
    const es = MockEventSource.instances[0];
    act(() => {
      es.emit({
        ts: new Date().toISOString(),
        level: "INFO",
        msg: "user logged in",
        attrs: { module: "auth", username: "alice" },
      });
      es.emit({
        ts: new Date().toISOString(),
        level: "INFO",
        msg: "library scan completed",
        attrs: { module: "scanner" },
      });
    });
    // Ambos visibles antes del filtro.
    expect(screen.getByText("user logged in")).toBeInTheDocument();
    expect(screen.getByText("library scan completed")).toBeInTheDocument();

    // Search "alice" -> solo el de auth.
    fireEvent.change(screen.getByPlaceholderText(/buscar/i), {
      target: { value: "alice" },
    });
    expect(screen.getByText("user logged in")).toBeInTheDocument();
    expect(screen.queryByText("library scan completed")).toBeNull();
  });

  // Click en chip de modulo activa el filtro - cero entries de
  // modulos distintos al clicado.
  it("clicking a module chip filters entries to that module", () => {
    render(<LogsPanel />);
    const es = MockEventSource.instances[0];
    act(() => {
      es.emit({
        ts: new Date().toISOString(),
        level: "INFO",
        msg: "user logged in",
        attrs: { module: "auth" },
      });
      es.emit({
        ts: new Date().toISOString(),
        level: "INFO",
        msg: "scan started",
        attrs: { module: "scanner" },
      });
    });

    // Click el chip "auth" (boton dentro de un <li> con texto "auth").
    // Hay 2 botones con texto "auth": el chip del toolbar arriba y
    // el chip inline en la entrada. Cualquiera de los dos activa.
    const authChips = screen.getAllByRole("button", { name: /^auth$/ });
    expect(authChips.length).toBeGreaterThan(0);
    fireEvent.click(authChips[0]);

    expect(screen.getByText("user logged in")).toBeInTheDocument();
    expect(screen.queryByText("scan started")).toBeNull();
  });
});

describe("LogsPanel copiar", () => {
  beforeEach(() => vi.stubGlobal("isSecureContext", true));
  afterEach(() => vi.unstubAllGlobals());

  it("no marca copiado si el portapapeles falla", async () => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: () => Promise.reject(new Error("denied")) },
    });
    const { container } = render(<LogsPanel />);
    emitInfo("algo");
    await act(async () => {
      fireEvent.click(screen.getByTitle("Copiar JSON"));
      await Promise.resolve();
    });
    expect(container.querySelector(".lucide-check")).toBeNull();
  });

  it("marca copiado cuando el portapapeles acepta", async () => {
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: () => Promise.resolve() },
    });
    const { container } = render(<LogsPanel />);
    emitInfo("algo");
    await act(async () => {
      fireEvent.click(screen.getByTitle("Copiar JSON"));
      await Promise.resolve();
    });
    await waitFor(() => expect(container.querySelector(".lucide-check")).not.toBeNull());
  });
});

describe("LogsPanel, seguir el final", () => {
  // jsdom no mide: la caja enseña 100 px y cada fila ocupa 40.
  const alto = () => document.querySelectorAll("li").length * 40;
  beforeEach(() => {
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(100);
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(alto);
  });
  afterEach(() => void vi.restoreAllMocks());

  const emitir = (n: number) =>
    act(() => {
      for (let i = 0; i < n; i++) {
        MockEventSource.instances[0].emit({ seq: Math.random(), ts: new Date().toISOString(), level: "INFO", msg: "x" });
      }
    });
  const caja = () => document.querySelector("li")!.closest("div")!;

  // Con más de una línea de golpe se quedaba donde estaba: al abrir, en lo
  // más viejo.
  it("abre abajo y sigue las nuevas aunque lleguen juntas", () => {
    render(<LogsPanel />);
    emitir(10);
    expect(caja().scrollTop).toBe(alto());
    emitir(5);
    expect(caja().scrollTop).toBe(alto());
  });

  // El navegador avisa del scroll en el fotograma siguiente: si para
  // entonces ha llegado otra línea, no es que se haya subido a leer.
  it("no toma por lectura el scroll que hace él mismo", () => {
    render(<LogsPanel />);
    emitir(10);
    const mide = vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(alto() + 200);
    fireEvent.scroll(caja());
    mide.mockImplementation(alto);
    emitir(5);
    expect(caja().scrollTop).toBe(alto());
  });

  it("si se ha subido a leer, no se mueve", () => {
    render(<LogsPanel />);
    emitir(10);
    caja().scrollTop = 50;
    fireEvent.scroll(caja());
    emitir(1);
    expect(caja().scrollTop).toBe(50);
  });
});
