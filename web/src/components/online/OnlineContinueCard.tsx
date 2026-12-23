import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { X } from "lucide-react";
import type { OnlineProgress } from "@/api/types";
import { SourceBadge } from "./SourceBadge";

// Una tarjeta de "Seguir viendo" para lo online, como las de la
// biblioteca (LandscapeCard): fondo 16:9, barra de progreso y quitar.
// Lleva a la ficha con ?play=1: arranca donde se quedó.
export function OnlineContinueCard({ entry, onRemove }: { entry: OnlineProgress; onRemove: (e: OnlineProgress) => void }) {
  const { t } = useTranslation();
  const href = `/online/${encodeURIComponent(entry.type)}/${encodeURIComponent(entry.title_id)}?play=1`;
  const image = entry.backdrop_url || entry.poster_url;
  const pct = entry.duration > 0 ? (entry.position / entry.duration) * 100 : 0;
  return (
    <Link
      to={href}
      data-testid="online-continue-card"
      className="group flex w-[300px] flex-shrink-0 flex-col gap-2 md:w-[340px] lg:w-[380px] xl:w-[420px]"
    >
      <div className="relative aspect-[16/9] overflow-hidden rounded-(--radius-md) bg-bg-elevated">
        {image ? (
          <img
            src={image}
            alt=""
            loading="lazy"
            className="size-full object-cover transition-transform duration-300 group-hover:scale-105"
          />
        ) : (
          <div className="flex size-full items-center justify-center bg-gradient-to-br from-bg-elevated to-bg-card">
            <span className="text-2xl font-bold text-text-muted">{entry.title.charAt(0)}</span>
          </div>
        )}
        <div className="absolute inset-0 flex items-center justify-center bg-black/0 transition-colors duration-200 group-hover:bg-black/30">
          <div className="flex size-10 scale-90 items-center justify-center rounded-full bg-white/20 opacity-0 backdrop-blur-sm transition-all duration-200 group-hover:scale-100 group-hover:opacity-100">
            <svg className="ml-0.5 size-5 text-white" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
              <path d="M8 5v14l11-7z" />
            </svg>
          </div>
        </div>
        <button
          type="button"
          aria-label={t("home.removeFromContinueWatching")}
          title={t("home.removeFromContinueWatching")}
          onClick={(e) => {
            e.preventDefault();
            e.stopPropagation();
            onRemove(entry);
          }}
          className="absolute top-2 left-2 flex size-7 items-center justify-center rounded-full bg-black/70 text-white opacity-0 backdrop-blur-sm transition-opacity duration-200 group-focus-within:opacity-100 group-hover:opacity-100 hover:bg-black/85"
        >
          <X className="size-3.5" aria-hidden />
        </button>
        <SourceBadge source="online" className="absolute top-2 right-2" />
        {pct > 0 && pct < 100 && (
          <div className="absolute right-0 bottom-0 left-0 h-1 bg-black/50">
            <div className="h-full bg-accent" style={{ width: `${Math.max(2, pct)}%` }} />
          </div>
        )}
      </div>
      <div className="flex flex-col gap-0.5 px-0.5">
        <p className="truncate text-sm font-medium text-text-primary transition-colors group-hover:text-white">{entry.title}</p>
        {entry.episode_label && <p className="truncate text-xs text-text-muted">{entry.episode_label}</p>}
      </div>
    </Link>
  );
}
