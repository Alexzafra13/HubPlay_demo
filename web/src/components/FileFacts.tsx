import { useTranslation } from "react-i18next";
import { useIdentifyFile } from "@/api/hooks";
import type { ItemDetail } from "@/api/types";
import { languageLabel } from "@/components/player/audioTracks";
import { formatBytes } from "@/utils/formatBytes";

interface FileFactsProps {
  item: ItemDetail;
  onUseTitle?: (title: string) => void;
}

/** Lo que se sabe del fichero, para reconocer uno con el nombre equivocado. */
export function FileFacts({ item, onUseTitle }: FileFactsProps) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language.startsWith("es") ? "es" : "en";
  const embedded = useIdentifyFile(item.id).data?.embedded_title;
  const [folder, file] = (item.path ?? "").split(/[\\/]/).slice(-2);
  const video = item.media_streams.find((s) => s.type === "video");
  const languages = item.media_streams
    .filter((s) => s.type === "audio" && s.language !== "und")
    .map((s) => languageLabel(s.language, locale));
  const facts = [
    item.duration_ticks ? t("identify.minutes", { count: Math.round(item.duration_ticks / 600_000_000) }) : "",
    [...new Set(languages)].filter(Boolean).join(", "),
    video?.width ? `${video.width}×${video.height}` : "",
    formatBytes(item.size, ""),
  ].filter(Boolean);

  return (
    <div className="space-y-1 rounded-(--radius-md) border border-border bg-bg-card px-3 py-2 text-xs text-text-muted">
      <p className="break-all font-mono text-text-primary">{file ?? folder}</p>
      {file && folder && <p className="break-all">{t("identify.folder", { folder })}</p>}
      {facts.length > 0 && <p>{facts.join(" · ")}</p>}
      {embedded && (
        <p className="flex flex-wrap items-center gap-x-2">
          <span className="break-all">{t("identify.embeddedTitle", { title: embedded })}</span>
          {onUseTitle && (
            <button type="button" className="text-accent hover:underline" onClick={() => onUseTitle(embedded)}>
              {t("identify.useTitle")}
            </button>
          )}
        </p>
      )}
    </div>
  );
}
