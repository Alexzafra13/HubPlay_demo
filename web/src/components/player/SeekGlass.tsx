import { useEffect, useRef, useState } from "react";
import type { FC } from "react";
import { drawTrack } from "@/components/liquid-glass/controls/glass/draw";
import {
  PRESS,
  pressedLens,
  saturate,
  sliderOptics,
  stepSpring,
  type Spring,
} from "@/components/liquid-glass/controls/glass/physics";
import { useGlassCanvas } from "@/components/liquid-glass/controls/glass/useGlassCanvas";

// Dibujo de cristal de la barra de progreso, sacado del RangeSlider de la
// librería (que trae @ui-sdk para el comportamiento). Aquí solo pinta:
// el arrastre, el teclado y el lector siguen en el <input type=range>
// de SeekBar, que va encima, invisible. En reposo el tirador es una
// píldora blanca; al arrastrar se hace una lente que refracta la barra.

// Unidades de diseño del slider de la librería.
const TRACK = 32;
const LENS = { w: 245, h: 120 };
const REST = { w: 132, h: 68 };
const PRESS_LEAD = 22;
const MARGIN = { x: 80, top: 80, bottom: 220 };
/** Alto de la barra en px. */
const TRACK_PX = 6;
const UNIT = TRACK_PX / TRACK;

const ACCENT = "#14B8A6";
const TRACK_COLOR = "rgba(255,255,255,0.22)";
const BUFFERED = "rgba(255,255,255,0.38)";

// Ancho de la barra, que cambia al girar el móvil o redimensionar.
function useWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const update = () => setWidth(el.offsetWidth);
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  return [ref, width] as const;
}

export const SeekGlass: FC<{ fraction: number; buffered: number; pressed: boolean }> = ({
  fraction,
  buffered,
  pressed,
}) => {
  const [areaRef, areaW] = useWidth<HTMLDivElement>();
  const length = Math.max(areaW / UNIT, 1);
  const target = saturate(fraction);
  const sim = useRef<{ value: Spring; press: Spring }>({ value: { x: target, v: 0 }, press: { x: 0, v: 0 } });

  const glassCenter = () => {
    const s = sim.current;
    const lens = pressedLens(s.press.x, REST, LENS, 1, sliderOptics);
    const pc = saturate(s.press.x);
    const inset = lens.hx * (1 - 0.44 * pc);
    return { lens, x: Math.min(length - inset, Math.max(inset, s.value.x * length - PRESS_LEAD * pc)) };
  };

  const { canvasRef } = useGlassCanvas({
    width: areaW + MARGIN.x * 2 * UNIT,
    height: (MARGIN.top + MARGIN.bottom) * UNIT,
    unit: UNIT,
    step(dt, reduced) {
      const s = sim.current;
      const pressTarget = pressed ? 1 : 0;
      if (reduced) {
        s.value = { x: target, v: 0 };
        s.press = { x: pressTarget, v: 0 };
        return false;
      }
      // Sin arrastrar, el tirador va donde diga el vídeo sin muelle: así
      // solo se pinta una vez por `timeupdate` y no en cada fotograma.
      if (!pressed && s.press.x === 0) s.value = { x: target, v: 0 };
      const moving = stepSpring(s.value, target, 30, 1, dt);
      const pressing = stepSpring(s.press, pressTarget, PRESS.omega, PRESS.zeta, dt);
      return moving || pressing;
    },
    draw(bg) {
      const s = sim.current;
      const x0 = MARGIN.x * UNIT;
      const y = MARGIN.top * UNIT;
      drawTrack(bg, {
        x: x0,
        y,
        length: areaW,
        height: TRACK_PX,
        fillEnd: x0 + saturate(buffered) * areaW,
        track: TRACK_COLOR,
        accent: BUFFERED,
      });
      drawTrack(bg, {
        x: x0,
        y,
        length: 0,
        height: TRACK_PX,
        fillEnd: x0 + s.value.x * areaW,
        track: "transparent",
        accent: ACCENT,
      });
      const { lens, x } = glassCenter();
      return {
        ...lens,
        // La lente no ve el vídeo (solo refracta su propio lienzo): algo
        // de escarcha blanca para que no quede como una píldora negra.
        frost: Math.max(lens.frost, 0.3),
        x: MARGIN.x + x,
        y: MARGIN.top,
        stretchX: 1,
        stretchY: 1,
        shiftX: 0,
        frostCenter: "#ffffff",
        frostEdge: "#e9ebef",
      };
    },
  });

  return (
    <div ref={areaRef} aria-hidden className="pointer-events-none absolute inset-x-0 top-1/2 h-0">
      <canvas
        ref={canvasRef}
        className="absolute"
        style={{
          left: -MARGIN.x * UNIT,
          top: -MARGIN.top * UNIT,
          width: areaW + MARGIN.x * 2 * UNIT,
          height: (MARGIN.top + MARGIN.bottom) * UNIT,
          // Lo que se ve dentro de la lente donde no hay barra: casi negro,
          // como el vídeo de fondo.
          ["--glass-surface" as string]: "#0b0c0f",
        }}
      />
    </div>
  );
};
