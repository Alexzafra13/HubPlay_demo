import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { CSSProperties, KeyboardEvent as ReactKeyboardEvent } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import {
  GlassPopupAnchor,
  GlassPopupSurface,
  useGlassPopup,
} from "@/components/liquid-glass/glass-popup";
import type { HeroMenuItem } from "./HeroSection";

// Menú "más opciones" de la ficha: el menú sale del botón como una gota
// de cristal y vuelve a él al cerrar (GlassPopup con opening "stretch"). La
// librería espera el contrato de los popups de @ui-sdk; aquí lo cumplimos
// a mano para no traer esa dependencia: el contenido lleva `data-open`
// abierto, `data-ending-style` cerrando, `data-side`, y sigue montado
// hasta que acaban sus animaciones (el motor suelta la suya cuando el
// cristal ha vuelto al botón).

type Phase = "closed" | "open" | "closing";

interface Placement {
  side: "top" | "bottom";
  top: number;
  left?: number;
  right?: number;
}

const ROW_HEIGHT = 40;
const MENU_PADDING = 12;
const GAP = 8;
const MENU_WIDTH = 240;

// Arriba si cabe (los botones están al pie del hero); si no, abajo. Se
// alinea al borde derecho del botón cuando a la izquierda no cabe: en
// móvil el menú se salía de la pantalla. Coordenadas de ventana: el menú
// es `fixed` porque el lienzo del cristal sobresale de la caja y, en el
// flujo de la página, la ensanchaba y la pantalla bailaba al abrir.
function place(trigger: DOMRect, rows: number): Placement {
  const height = rows * ROW_HEIGHT + MENU_PADDING;
  const side = trigger.top >= height + GAP + 16 ? "top" : "bottom";
  const top =
    side === "top"
      ? trigger.top - GAP - height
      : trigger.bottom + GAP;
  const fitsRight = trigger.left + MENU_WIDTH <= window.innerWidth - 8;
  return fitsRight
    ? { side, top, left: trigger.left }
    : { side, top, right: document.documentElement.clientWidth - trigger.right };
}

export function HeroMenu({ items }: { items: HeroMenuItem[] }) {
  const { t } = useTranslation();
  // "stretch": el menú brota del botón como una gota y el botón se
  // queda con su icono ("grow" se tragaba el botón entero). "quick":
  // abre en 250 ms y cierra en 200; el ritmo por defecto se hacía lento.
  const popup = useGlassPopup({ opening: "stretch", tempo: "quick" });
  const [phase, setPhase] = useState<Phase>("closed");
  const [placement, setPlacement] = useState<Placement | null>(null);
  const [starting, setStarting] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);

  const open = () => {
    const trigger = triggerRef.current;
    if (!trigger) return;
    setPlacement(place(trigger.getBoundingClientRect(), items.length));
    setStarting(true);
    setPhase("open");
  };
  const close = () => setPhase((p) => (p === "open" ? "closing" : p));

  // Primer fotograma con data-starting-style, como hace @ui-sdk.
  useLayoutEffect(() => {
    if (!starting) return;
    const id = requestAnimationFrame(() => setStarting(false));
    return () => cancelAnimationFrame(id);
  }, [starting]);

  // Al abrir, el foco va al primer elemento (teclado y lector).
  useEffect(() => {
    if (phase !== "open") return;
    contentRef.current?.querySelector<HTMLElement>("[role=menuitem]")?.focus({ preventScroll: true });
  }, [phase]);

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
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    window.addEventListener("scroll", close, { passive: true });
    return () => {
      window.removeEventListener("scroll", close);
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [phase]);

  const onMenuKey = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const rows = Array.from(e.currentTarget.querySelectorAll<HTMLElement>("[role=menuitem]"));
    const at = rows.indexOf(document.activeElement as HTMLElement);
    const next = e.key === "ArrowDown" ? at + 1 : at - 1;
    rows[(next + rows.length) % rows.length]?.focus();
  };

  if (items.length === 0) return null;

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        data-glass-host=""
        onClick={() => (phase === "open" ? close() : open())}
        className="relative flex size-12 shrink-0 cursor-pointer items-center justify-center rounded-full border border-white/20 bg-black/40 text-white md:size-11"
        aria-label={t("common.moreOptions")}
        aria-haspopup="menu"
        aria-expanded={phase === "open"}
      >
        <GlassPopupAnchor popup={popup} />
        <span className="inline-flex">
          <svg className="size-5" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
            <circle cx="12" cy="5" r="1.5" />
            <circle cx="12" cy="12" r="1.5" />
            <circle cx="12" cy="19" r="1.5" />
          </svg>
        </span>
      </button>

      {phase !== "closed" &&
        placement &&
        createPortal(
          <div
            ref={contentRef}
            data-glass-popup=""
            data-glass-skip=""
            data-side={placement.side}
            data-open={phase === "open" ? "" : undefined}
            data-closed={phase === "closing" ? "" : undefined}
            data-ending-style={phase === "closing" ? "" : undefined}
            data-starting-style={starting ? "" : undefined}
            className="fixed z-50 w-max min-w-44 max-w-[calc(100vw-16px)] rounded-3xl p-1.5 text-[15px] text-white"
            style={{ top: placement.top, left: placement.left, right: placement.right }}
          >
            <GlassPopupSurface popup={popup} />
            <div role="menu" aria-label={t("common.moreOptions")} className="flex flex-col" onKeyDown={onMenuKey}>
              {items.map((item, i) => (
                <button
                  // El label es único dentro del menú y visible al usuario.
                  key={item.label}
                  type="button"
                  role="menuitem"
                  tabIndex={-1}
                  style={{ "--glass-i": i } as CSSProperties}
                  onClick={() => {
                    close();
                    item.onClick();
                  }}
                  className={[
                    "relative flex h-10 cursor-pointer items-center gap-2.5 rounded-2xl px-3.5 font-medium whitespace-nowrap outline-none select-none hover:bg-white/10 focus-visible:bg-white/10",
                    item.variant === "danger" ? "text-red-400" : "text-white",
                  ].join(" ")}
                >
                  <span className="flex size-4 shrink-0 items-center justify-center opacity-80">{item.icon}</span>
                  {item.label}
                </button>
              ))}
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}
