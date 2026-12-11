import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { InputHTMLAttributes, PointerEvent as ReactPointerEvent } from "react";
import { drawTrack, roundRect, scaleOptics } from "@/components/liquid-glass/controls/glass/draw";
import {
  PRESS,
  pressedLens,
  saturate,
  sliderOptics,
  stepSpring,
  type Spring,
} from "@/components/liquid-glass/controls/glass/physics";
import type {
  GlassViewHandle,
  GlassViewSpec,
} from "@/components/liquid-glass/controls/glass/runtime";

// Interruptor y casilla de cristal, con el dibujo del Switch y el Checkbox
// de la librería (que traen @ui-sdk para el comportamiento). Aquí el
// comportamiento es el control nativo, invisible encima del lienzo: el
// clic, el teclado, el <label> y el lector de pantalla funcionan igual
// que antes.
//
// Rendimiento (la tabla de permisos tiene decenas): el lienzo solo se
// repinta cuando cambia su estado, no en cada render de la página como
// hace useGlassCanvas; sin luz que siga al ratón, que repintaba todas las
// casillas visibles a cada movimiento; y el motor no dibuja lo que está
// fuera de la pantalla.

const ACCENT = "#14B8A6";

/** Registra el lienzo en el motor compartido y lo repinta solo cuando cambia `key`. */
function useGlassView(spec: GlassViewSpec, key: string) {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const specRef = useRef(spec);
  // El motor lee la descripción en cada fotograma: la del último render.
  useLayoutEffect(() => {
    specRef.current = spec;
  });
  const handle = useRef<GlassViewHandle | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    let disposed = false;
    import("@/components/liquid-glass/controls/glass/runtime")
      .then(({ getGlassRuntime }) => getGlassRuntime())
      .then((runtime) => runtime.createView(canvas, () => specRef.current))
      .then((view) => {
        if (disposed) view.dispose();
        else handle.current = view;
      })
      .catch(() => {
        // Sin WebGL queda el control nativo, que sigue funcionando.
      });
    return () => {
      disposed = true;
      handle.current?.dispose();
      handle.current = null;
    };
  }, []);

  useEffect(() => {
    handle.current?.invalidate();
  }, [key]);

  return canvasRef;
}

type NativeProps = Omit<InputHTMLAttributes<HTMLInputElement>, "type" | "size">;

// ─── Casilla ────────────────────────────────────────────────────────────

// Unidades de la librería: una tapa de cristal de 100 sobre una caja hundida.
const BOX = 100;
const CAP = 1.2;
const REST_BEND = 0.55;
const SWELL = 1.18;
const BOX_MARGIN = { x: 40, top: 40, bottom: 120 };

/** `<input type="checkbox">` de cristal: mismas props, mismo comportamiento. */
export function GlassCheckbox({ className = "", checked = false, disabled, ...rest }: NativeProps) {
  const box = 18;
  const unit = box / BOX;
  const on = !!checked;
  const sim = useRef<{ fill: Spring; press: Spring }>({ fill: { x: on ? 1 : 0, v: 0 }, press: { x: 0, v: 0 } });
  const [down, setDown] = useState(false);
  const size = {
    width: (BOX + BOX_MARGIN.x * 2) * unit,
    height: (BOX + BOX_MARGIN.top + BOX_MARGIN.bottom) * unit,
  };

  const canvasRef = useGlassView(
    {
      ...size,
      unit,
      step(dt, reduced) {
        const s = sim.current;
        if (reduced) {
          s.fill = { x: on ? 1 : 0, v: 0 };
          s.press = { x: down ? 1 : 0, v: 0 };
          return false;
        }
        const a = stepSpring(s.fill, on ? 1 : 0, 18, 1, dt);
        const b = stepSpring(s.press, down ? 1 : 0, PRESS.omega, PRESS.zeta, dt);
        return a || b;
      },
      draw(bg, _fg, tokens) {
        const s = sim.current;
        const x = BOX_MARGIN.x * unit;
        const y = BOX_MARGIN.top * unit;
        const r = (30 / BOX) * box;
        roundRect(bg, x, y, box, box, r);
        bg.fillStyle = tokens.well;
        bg.fill();
        const p = saturate(s.fill.x);
        if (p > 0) {
          bg.save();
          bg.globalAlpha = p;
          roundRect(bg, x, y, box, box, r);
          bg.fillStyle = ACCENT;
          bg.fill();
          drawCheck(bg, p, x + box / 2, y + box / 2, box);
          bg.restore();
        }
        const scaled = scaleOptics(sliderOptics, (BOX * CAP * SWELL) / 120);
        const o = { ...scaled, restRefraction: scaled.refraction * REST_BEND, cornerRadius: 30 * CAP * SWELL };
        const lens = pressedLens(s.press.x, { w: BOX * CAP, h: BOX * CAP }, { w: BOX * CAP * SWELL, h: BOX * CAP * SWELL }, 0, o);
        lens.radius = 30 * (lens.hy / (BOX / 2));
        return { ...lens, x: BOX_MARGIN.x + BOX / 2, y: BOX_MARGIN.top + BOX / 2, stretchX: 1, stretchY: 1, shiftX: 0 };
      },
    },
    `${on}:${down}`,
  );

  const press = (next: boolean) => () => setDown(next);

  return (
    <span
      data-theme="dark"
      className={`relative inline-flex size-[18px] shrink-0 ${disabled ? "opacity-40" : ""} ${className}`}
    >
      <canvas
        ref={canvasRef}
        aria-hidden="true"
        className="pointer-events-none absolute"
        style={{ left: -BOX_MARGIN.x * unit, top: -BOX_MARGIN.top * unit, ...size }}
      />
      <input
        {...rest}
        type="checkbox"
        checked={on}
        disabled={disabled}
        onPointerDown={press(true)}
        onPointerUp={press(false)}
        onPointerLeave={press(false)}
        onPointerCancel={press(false)}
        className="peer absolute inset-0 m-0 size-full cursor-pointer appearance-none rounded-[5px] opacity-0 disabled:cursor-not-allowed"
      />
      <span
        aria-hidden="true"
        className="pointer-events-none absolute -inset-0.5 rounded-[7px] peer-focus-visible:ring-2 peer-focus-visible:ring-accent"
      />
    </span>
  );
}

function drawCheck(ctx: CanvasRenderingContext2D, progress: number, cx: number, cy: number, b: number) {
  if (progress <= 0.02) return;
  // El trazo se dibuja a medida que llega el relleno.
  const pts = [
    [-0.27, 0.02],
    [-0.08, 0.2],
    [0.29, -0.2],
  ].map(([px, py]) => [cx + px * b, cy + py * b]);
  const l1 = Math.hypot(pts[1][0] - pts[0][0], pts[1][1] - pts[0][1]);
  const l2 = Math.hypot(pts[2][0] - pts[1][0], pts[2][1] - pts[1][1]);
  ctx.save();
  ctx.strokeStyle = "#ffffff";
  ctx.lineWidth = b * 0.13;
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  ctx.setLineDash([l1 + l2, l1 + l2]);
  ctx.lineDashOffset = (l1 + l2) * (1 - progress);
  ctx.beginPath();
  ctx.moveTo(pts[0][0], pts[0][1]);
  ctx.lineTo(pts[1][0], pts[1][1]);
  ctx.lineTo(pts[2][0], pts[2][1]);
  ctx.stroke();
  ctx.restore();
}

// ─── Interruptor ────────────────────────────────────────────────────────

// Unidades de la librería: pista de 60 de alto con un tirador de 51.
const TRACK = { w: 137, h: 60 };
const KNOB = { w: 81, h: 51 };
const PAD = (TRACK.h - KNOB.h) / 2;
const SW_MARGIN = { x: 60, top: 50, bottom: 130 };
const TRAVEL = TRACK.w - KNOB.w - PAD * 2;
const LENS_SCALE = 1.55;

interface GlassSwitchProps {
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  id?: string;
  "aria-label"?: string;
  "aria-labelledby"?: string;
  "aria-describedby"?: string;
  className?: string;
}

/** Interruptor de cristal: un `<button role="switch">`. */
export function GlassSwitch({ checked, onChange, disabled, className = "", ...aria }: GlassSwitchProps) {
  const height = 26;
  const unit = height / TRACK.h;
  const w = TRACK.w * unit;
  const sim = useRef<{ pos: Spring; press: Spring }>({ pos: { x: checked ? 1 : 0, v: 0 }, press: { x: 0, v: 0 } });
  const [pressed, setPressed] = useState(false);

  const canvasRef = useGlassView(
    {
      width: (TRACK.w + SW_MARGIN.x * 2) * unit,
      height: (TRACK.h + SW_MARGIN.top + SW_MARGIN.bottom) * unit,
      unit,
      step(dt, reduced) {
        const s = sim.current;
        const target = checked ? 1 : 0;
        if (reduced) {
          s.pos = { x: target, v: 0 };
          s.press = { x: pressed ? 1 : 0, v: 0 };
          return false;
        }
        // El tirador se hincha en lente mientras cruza la pista y luego se asienta.
        const travelling = Math.abs(s.pos.x - target) > 0.08;
        const a = stepSpring(s.pos, target, 15, 0.7, dt);
        const b = stepSpring(s.press, pressed || travelling ? 1 : 0, PRESS.omega, PRESS.zeta, dt);
        return a || b;
      },
      draw(bg) {
        const s = sim.current;
        drawTrack(bg, {
          x: SW_MARGIN.x * unit,
          y: (SW_MARGIN.top + TRACK.h / 2) * unit,
          length: w,
          height,
          fillEnd: (SW_MARGIN.x + TRACK.w) * unit,
          track: "rgba(255,255,255,0.16)",
          accent: ACCENT,
          fillOpacity: saturate(s.pos.x),
        });
        const k = (KNOB.h * LENS_SCALE) / 120;
        const o = { ...scaleOptics(sliderOptics, k), refraction: 26, cornerRadius: 999 };
        const lens = pressedLens(s.press.x, KNOB, { w: KNOB.w * LENS_SCALE, h: KNOB.h * LENS_SCALE }, 1, o);
        return {
          ...lens,
          x: SW_MARGIN.x + PAD + KNOB.w / 2 + s.pos.x * TRAVEL,
          y: SW_MARGIN.top + TRACK.h / 2,
          stretchX: 1,
          stretchY: 1,
          shiftX: 0,
          // En reposo el tirador es una píldora blanca.
          frostCenter: "#ffffff",
          frostEdge: "#e9ebef",
        };
      },
    },
    `${checked}:${pressed}`,
  );

  const release = () => setPressed(false);
  return (
    <button
      {...aria}
      type="button"
      role="switch"
      aria-checked={checked}
      disabled={disabled}
      data-theme="dark"
      onClick={() => onChange(!checked)}
      onPointerDown={(e: ReactPointerEvent) => e.button === 0 && setPressed(true)}
      onPointerUp={release}
      onPointerLeave={release}
      onPointerCancel={release}
      className={`relative shrink-0 cursor-pointer rounded-full outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-bg-base disabled:cursor-not-allowed disabled:opacity-40 ${className}`}
      style={{ width: w, height }}
    >
      <canvas
        ref={canvasRef}
        aria-hidden="true"
        className="pointer-events-none absolute"
        style={{
          left: -SW_MARGIN.x * unit,
          top: -SW_MARGIN.top * unit,
          width: (TRACK.w + SW_MARGIN.x * 2) * unit,
          height: (TRACK.h + SW_MARGIN.top + SW_MARGIN.bottom) * unit,
        }}
      />
    </button>
  );
}
