import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, Copy } from "lucide-react";
import { copyText } from "@/utils/clipboard";
import { Button } from "./Button";

interface Props {
  text: string;
  /** Texto del botón; por defecto "Copiar". */
  label?: string;
}

// Botón "Copiar" que pasa a "¡Copiado!" 2 s si de verdad se copió
// (también por HTTP, ver copyText).
export function CopyTextButton({ text, label }: Props) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const onClick = async () => {
    if (await copyText(text)) {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 2000);
    }
  };
  return (
    <Button variant="secondary" size="sm" onClick={onClick}>
      {copied ? <Check className="size-3.5" aria-hidden="true" /> : <Copy className="size-3.5" aria-hidden="true" />}
      {copied ? t("common.copied") : (label ?? t("common.copy"))}
    </Button>
  );
}
