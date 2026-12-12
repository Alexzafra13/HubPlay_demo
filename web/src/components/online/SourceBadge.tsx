import { Folder, Globe } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { OnlineSource } from "@/api/types";

// Lo que llega del servidor, sin más lógica: 📁 en tu biblioteca, 🌐 online.
export function SourceBadge({ source, className = "" }: { source: OnlineSource; className?: string }) {
  const { t } = useTranslation();
  const local = source === "local";
  const label = local
    ? t("online.sourceLocal", { defaultValue: "En tu biblioteca" })
    : t("online.sourceOnline", { defaultValue: "Online" });
  const Icon = local ? Folder : Globe;
  return (
    <span
      title={label}
      className={`inline-flex items-center gap-1 rounded-full bg-black/65 px-1.5 py-0.5 text-[11px] font-medium text-white backdrop-blur-sm ${className}`}
    >
      <Icon className={`size-3 ${local ? "text-accent" : "text-white/80"}`} aria-hidden />
      <span className="sr-only sm:not-sr-only">{label}</span>
    </span>
  );
}
