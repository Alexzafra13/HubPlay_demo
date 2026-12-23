import { memo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import type { OnlineTitle } from "@/api/types";
import { SourceBadge } from "./SourceBadge";
import { onlineHref } from "./onlineHref";

export const OnlineCard = memo(function OnlineCard({ title }: { title: OnlineTitle }) {
  // Hay add-ons que anuncian pósters que ya no existen: mejor la inicial
  // que el icono de imagen rota del navegador.
  const [broken, setBroken] = useState(false);
  const { t } = useTranslation();
  return (
    <Link
      to={onlineHref(title)}
      data-testid="online-card"
      className="group flex flex-col rounded-(--radius-lg) outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-bg-card"
    >
      <div className="relative aspect-[2/3] overflow-hidden rounded-(--radius-lg) bg-bg-elevated ring-1 ring-border/40 transition-all duration-300 group-hover:scale-[1.03] group-hover:ring-accent/40">
        {title.poster_url && !broken ? (
          <img
            src={title.poster_url}
            onError={() => setBroken(true)}
            alt=""
            loading="lazy"
            decoding="async"
            className="size-full object-cover"
          />
        ) : (
          <div className="flex size-full items-center justify-center bg-gradient-to-br from-bg-elevated to-bg-card">
            <span className="text-4xl font-bold text-text-muted">{title.title.charAt(0).toUpperCase()}</span>
          </div>
        )}
        <SourceBadge source={title.source} className="absolute left-2 top-2" />
        {title.other_lang && (
          // De Tendencias salen títulos sin audio en tu idioma: se dice
          // antes de abrirlos (solo cuando ya se sabe).
          <span className="absolute right-2 bottom-2 rounded-full bg-black/70 px-1.5 py-0.5 text-[11px] font-medium text-white backdrop-blur-sm">
            {t("online.otherLangBadge")}
          </span>
        )}
      </div>
      <p className="mt-2 truncate text-sm font-medium text-text-primary">{title.title}</p>
      {title.year != null && <p className="text-xs text-text-muted">{title.year}</p>}
    </Link>
  );
});
