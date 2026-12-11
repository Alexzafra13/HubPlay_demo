import { useTranslation } from "react-i18next";
import { GlassPanel } from "@/components/common/GlassPanel";

// Créditos de las fuentes de metadatos. TMDb exige este aviso en la app
// para usar su API (sus términos de uso de la API).
export function AboutPanel() {
  const { t } = useTranslation();
  return (
    <GlassPanel flat className="flex flex-col gap-3 p-5 text-sm text-text-secondary">
      <p>
        {t("settings.about.tmdbNotice")}{" "}
        <a
          href="https://www.themoviedb.org"
          target="_blank"
          rel="noopener noreferrer"
          className="text-accent hover:underline"
        >
          themoviedb.org
        </a>
      </p>
      <p>
        {t("settings.about.fanartNotice")}{" "}
        <a
          href="https://fanart.tv"
          target="_blank"
          rel="noopener noreferrer"
          className="text-accent hover:underline"
        >
          fanart.tv
        </a>
      </p>
    </GlassPanel>
  );
}
