import { useEffect, useRef, useState, type FC, type ReactNode } from "react";
import { useIsMobile } from "@/hooks/useIsMobile";
import { BottomSheet, SheetRow, SheetSection } from "./BottomSheet";

type Tint = "success" | "warning";

const TINT_CLASS: Record<Tint | "none", string> = {
  none: "text-white/80 hover:text-white hover:bg-white/10",
  success: "text-success hover:text-success hover:bg-success/15 ring-1 ring-success/40",
  warning: "text-warning hover:text-warning hover:bg-warning/15 ring-1 ring-warning/40",
};

interface PickerButtonProps {
  /** aria-label y título del menú. */
  label: string;
  icon: FC;
  /** Texto junto al icono (solo escritorio). */
  textLabel?: string;
  textLabelClass?: string;
  tint?: Tint;
  disabled?: boolean;
  /** Avisa al padre para que no oculte los controles con el menú abierto. */
  onOpenChange?: (open: boolean) => void;
  /** Contenido del menú; `close` lo cierra tras elegir. */
  children: (close: () => void) => ReactNode;
}

/** Botón que abre un menú: hoja inferior en móvil, desplegable en escritorio. */
export const PickerButton: FC<PickerButtonProps> = ({
  label,
  icon: Icon,
  textLabel,
  textLabelClass = "",
  tint,
  disabled,
  onOpenChange,
  children,
}) => {
  const [open, setOpen] = useState(false);
  const isMobile = useIsMobile();
  const wrapperRef = useRef<HTMLDivElement | null>(null);

  // Desde un efecto y no desde el setState: así también se avisa del
  // cierre si el botón desaparece con el menú abierto.
  const reportRef = useRef(onOpenChange);
  useEffect(() => {
    reportRef.current = onOpenChange;
  });
  useEffect(() => {
    if (!open) return;
    reportRef.current?.(true);
    return () => reportRef.current?.(false);
  }, [open]);

  // Desplegable de escritorio (la hoja de móvil ya lo hace sola): se
  // cierra al pulsar fuera o con Escape. mousedown y no click, para que
  // otro botón de menú nos cierre antes de abrir el suyo. Escape se
  // captura antes que los atajos del reproductor, que si no lo cerraban
  // entero (PB-33).
  useEffect(() => {
    if (!open || isMobile) return;
    const onDown = (e: MouseEvent) => {
      if (!wrapperRef.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      e.stopPropagation();
      setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey, true);
    return () => {
      document.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey, true);
    };
  }, [open, isMobile]);

  const close = () => setOpen(false);
  const content = children(close);

  return (
    <div ref={wrapperRef} className="relative">
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation();
          if (!disabled) setOpen((v) => !v);
        }}
        disabled={disabled}
        className={[
          // En móvil, área de toque de ~44 px.
          "inline-flex cursor-pointer items-center gap-1.5 rounded-[--radius-sm] p-2 transition-colors sm:p-1.5",
          disabled ? "cursor-not-allowed opacity-40" : TINT_CLASS[tint ?? "none"],
        ].join(" ")}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
      >
        <Icon />
        {textLabel && <span className={`hidden text-xs font-semibold sm:inline ${textLabelClass}`}>{textLabel}</span>}
      </button>

      {isMobile ? (
        <BottomSheet open={open} title={label} onClose={close}>
          {content}
        </BottomSheet>
      ) : (
        open && (
          <div className="absolute bottom-full right-0 z-30 mb-2 min-w-[240px] max-w-[calc(100vw-1.5rem)]">
            <div className="rounded-[--radius-md] border border-border bg-bg-card/95 px-1 py-1 shadow-xl backdrop-blur-md">
              <div className="px-3 py-1.5 text-xs font-medium uppercase tracking-wide text-text-muted">{label}</div>
              {content}
            </div>
          </div>
        )
      )}
    </div>
  );
};

interface TrackOption {
  id: number;
  label: string;
  sublabel?: string;
}

interface TrackButtonProps {
  label: string;
  icon: FC;
  options: TrackOption[];
  currentId: number;
  /** Fila inicial con id -1 ("Ninguno"). */
  offLabel?: string;
  onSelect: (id: number) => void;
  onOpenChange?: (open: boolean) => void;
}

/** Selector de pista (audio o subtítulos). */
export const TrackButton: FC<TrackButtonProps> = ({ options, currentId, offLabel, onSelect, ...button }) => (
  <PickerButton {...button}>
    {(close) => {
      const pick = (id: number) => {
        onSelect(id);
        close();
      };
      return (
        <SheetSection>
          {offLabel && <SheetRow selected={currentId === -1} label={offLabel} onClick={() => pick(-1)} />}
          {options.map((opt) => (
            <SheetRow
              key={opt.id}
              selected={currentId === opt.id}
              label={opt.label}
              sublabel={opt.sublabel}
              onClick={() => pick(opt.id)}
            />
          ))}
        </SheetSection>
      );
    }}
  </PickerButton>
);
