import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { copyText } from "@/utils/clipboard";

export interface CopyToClipboardButtonProps {
  /** Texto a copiar al portapapeles. */
  value: string;
  /** Label accesible — aria-label + title del botón. */
  label: string;
  /** Tamaño del icono en px. Default 12 (para usar dentro de filas KV
   *  finas). 14-16 cuadra mejor cuando el botón está suelto. */
  iconSize?: number;
  className?: string;
}

/**
 * CopyToClipboardButton — botón compacto con icono que copia un string
 * al portapapeles y muestra un check verde 2s tras el click. Pensado
 * para valores que el operador quiere compartir (URL del LAN mDNS,
 * tokens, fingerprints).
 *
 * Funciona también por HTTP (ver copyText); si aun así no se puede, no
 * marca el check y el valor sigue seleccionable a mano.
 */
export function CopyToClipboardButton({
  value,
  label,
  iconSize = 12,
  className = "",
}: CopyToClipboardButtonProps) {
  const [copied, setCopied] = useState(false);

  async function onClick() {
    if (await copyText(value)) {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    }
  }

  return (
    <button
      type="button"
      onClick={onClick}
      aria-label={label}
      title={label}
      data-testid="copy-to-clipboard"
      className={[
        "inline-flex flex-none items-center justify-center rounded p-1",
        "text-text-muted hover:text-text-primary hover:bg-bg-hover transition-colors",
        className,
      ].join(" ")}
    >
      {copied ? (
        <Check size={iconSize} className="text-green-500" aria-hidden />
      ) : (
        <Copy size={iconSize} aria-hidden />
      )}
    </button>
  );
}
