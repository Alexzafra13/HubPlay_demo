import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { CSSProperties, KeyboardEvent as ReactKeyboardEvent, ReactNode } from "react";
import { createPortal } from "react-dom";
import {
  GlassPopupAnchor,
  GlassPopupSurface,
  useGlassPopup,
} from "@/components/liquid-glass/glass-popup";
import { useCoarsePointer } from "@/hooks/useCoarsePointer";

// Menú de cristal común (ficha, tarjetas de admin, avatar, selectores de
// pista): el menú sale del botón como una gota y vuelve a él al cerrar
// (GlassPopup "stretch"). La librería espera el contrato de los popups de
// @ui-sdk; aquí se cumple a mano para no traer esa dependencia: el
// contenido lleva `data-open` abierto, `data-ending-style` cerrando,
// `data-side`, y sigue montado hasta que acaban sus animaciones (el motor
// suelta la suya cuando el cristal ha vuelto al botón).
//
// En pantallas táctiles el menú es cristal esmerilado de CSS con un fundido:
// la gota de WebGL copia su lienzo a pantalla en cada fotograma y en el
// móvil (sobre todo iPhone) la apertura iba a tirones.

export interface GlassMenuItem {
  label: string;
  onSelect: () => void;
  icon?: ReactNode;
  hint?: string;
  danger?: boolean;
  disabled?: boolean;
  /** Con valor, la fila es una opción marcable (selector). */
  checked?: boolean;
}

interface GlassMenuProps {
  items: GlassMenuItem[];
  /** Nombre del botón y del menú para lectores de pantalla. */
  label: string;
  /** Lo que se ve dentro del botón. */
  trigger: ReactNode;
  triggerClassName: string;
  /** Cabecera fija sobre las opciones (p. ej. el usuario en el avatar). */
  header?: ReactNode;
  /** Lado preferido; si no cabe, el otro. */
  prefer?: "top" | "bottom";
  /** El menú al menos tan ancho como el botón (selectores). */
  matchWidth?: boolean;
  /** Id del botón, para un `<label htmlFor>`. */
  id?: string;
  disabled?: boolean;
}

type Phase = "closed" | "open" | "closing";

interface Placement {
  side: "top" | "bottom";
  top: number;
  left?: number;
  right?: number;
  minWidth?: number;
  maxHeight?: number;
}

const GAP = 8;
const EDGE = 8;

// Coordenadas de ventana: el menú es `fixed` porque el lienzo del cristal
// sobresale de la caja y, en el flujo de la página, la ensanchaba y la
// pantalla bailaba al abrir. Lado preferido si cabe; si no, el de más
// sitio, y las opciones se desplazan dentro.
function place(
  trigger: DOMRect,
  size: { width: number; height: number },
  prefer: "top" | "bottom",
  matchWidth: boolean,
): Placement {
  const vh = window.innerHeight;
  const vw = document.documentElement.clientWidth;
  const above = trigger.top - GAP - EDGE;
  const below = vh - trigger.bottom - GAP - EDGE;
  const fits = (s: "top" | "bottom") => (s === "top" ? above : below) >= size.height;
  const other = prefer === "top" ? "bottom" : "top";
  const side = fits(prefer) ? prefer : fits(other) ? other : above > below ? "top" : "bottom";
  const room = side === "top" ? above : below;
  const height = Math.min(size.height, room);
  const top = side === "top" ? trigger.top - GAP - height : trigger.bottom + GAP;
  const width = Math.max(size.width, matchWidth ? trigger.width : 0);
  const minWidth = matchWidth ? trigger.width : undefined;
  const maxHeight = size.height > room ? room : undefined;
  // Alineado al borde izquierdo del botón si cabe; si no, al derecho, sin
  // salirse de la pantalla: en el móvil, con el botón hacia el centro, no
  // cabe por ningún lado.
  return trigger.left + width <= vw - EDGE
    ? { side, top, left: Math.max(EDGE, trigger.left), minWidth, maxHeight }
    : { side, top, right: Math.max(EDGE, Math.min(vw - trigger.right, vw - EDGE - width)), minWidth, maxHeight };
}

export function GlassMenu({
  items,
  label,
  trigger,
  triggerClassName,
  header,
  prefer = "top",
  matchWidth = false,
  id,
  disabled,
}: GlassMenuProps) {
  // "stretch": el menú brota del botón y el botón se queda con su icono
  // ("grow" se lo tragaba). "quick": 250 ms abrir, 200 cerrar.
  const popup = useGlassPopup({ opening: "stretch", tempo: "quick" });
  const light = useCoarsePointer();
  const [phase, setPhase] = useState<Phase>("closed");
  const [placement, setPlacement] = useState<Placement | null>(null);
  const [starting, setStarting] = useState(false);
  // El lienzo del botón se monta al acercarse (ratón, foco o dedo): cada
  // uno se apunta al motor del cristal y, con una tabla llena de
  // selectores, el desplazamiento iba más lento.
  const [armed, setArmed] = useState(false);
  const arm = () => setArmed(true);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);

  const open = () => {
    setPlacement(null);
    setStarting(true);
    setPhase("open");
  };
  const close = () => setPhase((p) => (p === "open" ? "closing" : p));

  // Se coloca midiendo el menú ya montado (oculto), antes de pintar.
  useLayoutEffect(() => {
    if (phase !== "open" || placement) return;
    const content = contentRef.current;
    const button = triggerRef.current;
    if (!content || !button) return;
    setPlacement(
      place(
        button.getBoundingClientRect(),
        { width: content.offsetWidth, height: content.offsetHeight },
        prefer,
        matchWidth,
      ),
    );
  }, [phase, placement, prefer, matchWidth]);

  // Primer fotograma con data-starting-style, como hace @ui-sdk.
  useLayoutEffect(() => {
    if (!starting || !placement) return;
    const id = requestAnimationFrame(() => setStarting(false));
    return () => cancelAnimationFrame(id);
  }, [starting, placement]);

  // Al abrir, el foco va a la opción marcada o a la primera.
  useEffect(() => {
    if (phase !== "open" || !placement) return;
    const content = contentRef.current;
    const target =
      content?.querySelector<HTMLElement>("[aria-checked=true]") ??
      content?.querySelector<HTMLElement>("[role^=menuitem]:not([disabled])");
    target?.focus({ preventScroll: true });
  }, [phase, placement]);

  // Cerrando: se desmonta cuando terminan todas las animaciones de dentro.
  // Se espera un fotograma para que el estilo de cierre ya las haya creado.
  useEffect(() => {
    if (phase !== "closing") return;
    let cancelled = false;
    const id = requestAnimationFrame(() => {
      // jsdom no implementa getAnimations.
      const anims = contentRef.current?.getAnimations?.({ subtree: true }) ?? [];
      void Promise.allSettled(anims.map((a) => a.finished)).then(() => {
        if (!cancelled) setPhase("closed");
      });
    });
    return () => {
      cancelled = true;
      cancelAnimationFrame(id);
    };
  }, [phase]);

  // Fuera del menú, Escape o desplazar la página cierran (es `fixed`: se
  // quedaría flotando lejos del botón).
  useEffect(() => {
    if (phase !== "open") return;
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node;
      if (contentRef.current?.contains(target) || triggerRef.current?.contains(target)) return;
      close();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      close();
      triggerRef.current?.focus();
    };
    // Solo un desplazamiento de verdad: HubGlass lanza `scroll` sintéticos
    // para repintar (imagen que carga, fin de transición) y el menú se
    // cerraba solo.
    const y0 = window.scrollY;
    const onScroll = () => {
      if (Math.abs(window.scrollY - y0) > 4) close();
    };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
      window.removeEventListener("scroll", onScroll);
    };
  }, [phase]);

  const onMenuKey = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Tab") {
      close();
      return;
    }
    const keys = ["ArrowDown", "ArrowUp", "Home", "End"];
    if (!keys.includes(e.key)) return;
    e.preventDefault();
    const rows = Array.from(
      e.currentTarget.querySelectorAll<HTMLElement>("[role^=menuitem]:not([disabled])"),
    );
    const at = rows.indexOf(document.activeElement as HTMLElement);
    const next =
      e.key === "Home" ? 0 : e.key === "End" ? rows.length - 1 : e.key === "ArrowDown" ? at + 1 : at - 1;
    rows[(next + rows.length) % rows.length]?.focus();
  };

  if (items.length === 0) return null;
  const selectable = items.some((it) => it.checked !== undefined);

  return (
    <>
      <button
        ref={triggerRef}
        id={id}
        disabled={disabled}
        type="button"
        data-glass-host={light ? undefined : ""}
        onPointerEnter={arm}
        onPointerDown={arm}
        onFocus={arm}
        onClick={() => {
          arm();
          if (phase === "open") close();
          else open();
        }}
        className={triggerClassName}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={phase === "open"}
      >
        {!light && armed && <GlassPopupAnchor popup={popup} />}
        {trigger}
      </button>

      {phase !== "closed" &&
        createPortal(
          <div
            ref={contentRef}
            data-glass-popup={light ? undefined : ""}
            data-glass-skip=""
            data-side={placement?.side ?? prefer}
            data-open={phase === "open" ? "" : undefined}
            data-closed={phase === "closing" ? "" : undefined}
            data-ending-style={phase === "closing" ? "" : undefined}
            data-starting-style={starting ? "" : undefined}
            className={[
              "fixed z-50 flex w-max min-w-44 max-w-[calc(100vw-16px)] flex-col rounded-3xl p-1.5 text-[15px] text-white",
              light &&
                "bg-neutral-900/80 shadow-2xl backdrop-blur-xl backdrop-saturate-150 transition-[opacity,translate] duration-150 ease-out data-ending-style:opacity-0 data-starting-style:opacity-0 data-[side=bottom]:data-starting-style:-translate-y-1 data-[side=top]:data-starting-style:translate-y-1",
            ]
              .filter(Boolean)
              .join(" ")}
            style={
              placement
                ? {
                    top: placement.top,
                    left: placement.left,
                    right: placement.right,
                    minWidth: placement.minWidth,
                    maxHeight: placement.maxHeight,
                  }
                : { top: 0, left: 0, visibility: "hidden" }
            }
          >
            {!light && <GlassPopupSurface popup={popup} />}
            {header}
            <div
              role="menu"
              aria-label={label}
              className="flex min-h-0 flex-col overflow-y-auto"
              onKeyDown={onMenuKey}
            >
              {items.map((item, i) => (
                <button
                  // Lista fija mientras está abierto; los nombres pueden
                  // repetirse (dos pistas del mismo idioma).
                  key={i}
                  type="button"
                  role={selectable ? "menuitemradio" : "menuitem"}
                  aria-checked={selectable ? item.checked === true : undefined}
                  tabIndex={-1}
                  disabled={item.disabled}
                  style={{ "--glass-i": i } as CSSProperties}
                  onClick={() => {
                    close();
                    item.onSelect();
                  }}
                  className={[
                    "relative flex min-h-10 shrink-0 cursor-pointer items-center gap-2.5 rounded-2xl px-3.5 py-2 text-left font-medium outline-none select-none hover:bg-white/10 focus-visible:bg-white/10 focus-visible:shadow-none! focus-visible:rounded-2xl! disabled:cursor-not-allowed disabled:hover:bg-transparent",
                    // Color y no opacidad: la animación de entrada del cristal
                    // maneja la opacidad de las filas.
                    item.disabled ? "text-white/40" : item.danger ? "text-red-400" : "text-white",
                  ].join(" ")}
                >
                  {selectable ? (
                    <span className="flex size-4 shrink-0 items-center justify-center">
                      {item.checked && CHECK}
                    </span>
                  ) : (
                    item.icon && (
                      <span className="flex size-4 shrink-0 items-center justify-center opacity-80">
                        {item.icon}
                      </span>
                    )
                  )}
                  <span className="min-w-0">
                    <span className="block whitespace-nowrap">{item.label}</span>
                    {item.hint && (
                      <span className="block max-w-64 text-xs font-normal whitespace-normal text-white/55">
                        {item.hint}
                      </span>
                    )}
                  </span>
                </button>
              ))}
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}

const CHECK = (
  <svg className="size-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2.5} aria-hidden>
    <path strokeLinecap="round" strokeLinejoin="round" d="M5 12.5l4.5 4.5L19 7.5" />
  </svg>
);
