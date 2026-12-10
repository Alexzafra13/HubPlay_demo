import { useState, type FC, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import type { MediaItem } from "@/api/types";
import type { HeroMenuItem } from "./HeroSection";
import { HeroTrailer } from "./HeroTrailer";
import { HeroMenu } from "./HeroMenu";
import { DetailHero, HeroFavoriteButton, HeroPlayButton } from "./DetailHero";
import { HeroFacts } from "./HeroFacts";
import { useTitleInBar } from "@/hooks/useTitleInBar";
import { ExternalIdRow, OverviewWithReadMore, StudioMark } from "./heroMeta";
import { formatPremiereDate } from "@/utils/heroMeta";
import { useUserPreference } from "@/api/hooks";
import { TRAILERS_ENABLED_PREF_KEY } from "@/utils/playbackPrefs";
import type { SeriesResumeMode } from "@/hooks/useSeriesResumeTarget";

interface SeriesHeroProps {
  item: MediaItem;
  resumeMode: SeriesResumeMode;
  resumeLabel: ReactNode; // "Reproducir" or "Seguir viendo S01E03"
  resumeProgressPercent: number | null;
  onPlay: () => void;
  onToggleFavorite: () => void;
  isFavorite: boolean;
  menuItems: HeroMenuItem[];
}

/**
 * SeriesHero — portada de series y temporadas. El esqueleto es el de
 * DetailHero (el mismo que las películas); aquí va lo propio de una
 * serie: fecha de estreno, episodios vistos y el botón que retoma por
 * donde ibas.
 */
const SeriesHero: FC<SeriesHeroProps> = ({
  item,
  resumeMode,
  resumeLabel,
  resumeProgressPercent,
  onPlay,
  onToggleFavorite,
  isFavorite,
  menuItems,
}) => {
  const { t, i18n } = useTranslation();
  const firstAirDate = formatPremiereDate(item.premiere_date, i18n.language);
  // Backdrop resolution priority:
  //   1. The item's own backdrop (full series, when present).
  //   2. The series's backdrop folded in by attachSeriesContext —
  //      relevant for season pages, which have a poster but no
  //      backdrop of their own. Falling back to the season's vertical
  //      poster looked terrible (stretched + portrait orientation in
  //      a 16:7 hero), so the series backdrop wins this slot before
  //      the poster ever does.
  //   3. The item's own poster (last resort, blurred underpainting).
  const heroBackdropUrl =
    item.backdrop_url ?? item.series_backdrop_url ?? item.poster_url ?? null;

  // Prefer the backend-precomputed palette (no decode delay, no extra
  // image fetch) and fall back to runtime extraction only when the
  // primary image was ingested before the extraction code shipped.
  // The hook is a no-op when imageUrl is null, so we skip the fetch
  // entirely on rows whose colours already arrived with the response.
  // Palette extraction lives in ItemDetail.tsx now (it owns the
  // page-wide aurora + publishes `--detail-tint`). The hero just
  // consumes that variable via the bottom-fade and the backdrop
  // image's mask — no per-hero palette state needed here.

  // When the trailer reveals, the static backdrop image fades out
  // so the two layers don't fight for attention (Plex / Netflix do
  // the same). Tracked here (not inside HeroTrailer) because the
  // <img> sits in a sibling tree — coordination has to happen at
  // the common parent.
  const [trailerActive, setTrailerActive] = useState(false);
  const [titleEl, setTitleEl] = useState<HTMLElement | null>(null);
  useTitleInBar(titleEl, item.title);

  // Cross-session opt-out, persisted in user_preferences. Default
  // true so a fresh account gets the Netflix-style preview without
  // having to find a setting first; users that find it intrusive
  // toggle it off in Settings → Reproducción and the embed never
  // mounts again on any device.
  const [trailersEnabled] = useUserPreference<boolean>(
    TRAILERS_ENABLED_PREF_KEY,
    true,
  );

  const progress = item.episode_progress;

  return (
    <DetailHero
      backdropUrl={heroBackdropUrl}
      posterUrl={item.poster_url ?? null}
      posterAlt={item.title}
      backdropHidden={trailerActive}
      trailer={
        item.trailer && (
          <HeroTrailer
            siteKey={item.trailer.site}
            videoKey={item.trailer.key}
            userOptedOut={!trailersEnabled}
            onReveal={() => setTrailerActive(true)}
            onDismiss={() => setTrailerActive(false)}
          />
        )
      }
      title={
        <>
          {item.logo_url ? (
            <img
              ref={setTitleEl}
              src={item.logo_url}
              alt={item.title}
              className="max-h-[72px] w-auto max-w-[80%] object-contain drop-shadow-lg md:max-h-[96px] md:max-w-full md:object-left"
            />
          ) : (
            <h1 ref={setTitleEl} className="text-3xl font-bold text-white drop-shadow-lg md:text-5xl">
              {item.title}
            </h1>
          )}
          {item.tagline && (
            <p className="text-sm italic text-white/75 drop-shadow-md">{item.tagline}</p>
          )}
        </>
      }
      facts={
        <HeroFacts
          date={firstAirDate ?? (item.year != null ? String(item.year) : null)}
          rating={item.community_rating}
          contentRating={item.content_rating}
          genres={item.genres}
          extra={
            // Episodios vistos de la serie: "¿por dónde voy?" sin bajar
            // a las temporadas.
            progress && progress.total > 0 && (
              <div className="flex items-center gap-3 text-xs text-white/85">
                <div
                  className="h-1.5 w-32 overflow-hidden rounded-full bg-white/15"
                  role="progressbar"
                  aria-valuemin={0}
                  aria-valuemax={progress.total}
                  aria-valuenow={progress.watched}
                >
                  <div
                    className="h-full bg-accent transition-all duration-500"
                    style={{ width: `${Math.min(100, (progress.watched / progress.total) * 100)}%` }}
                  />
                </div>
                <span>
                  {progress.watched >= progress.total
                    ? t("itemDetail.episodesAllWatched", { total: progress.total })
                    : t("itemDetail.episodesWatched", { watched: progress.watched, total: progress.total })}
                </span>
              </div>
            )
          }
        />
      }
      actions={
        <>
          <HeroPlayButton
            onClick={onPlay}
            label={resumeLabel}
            disabled={resumeMode === "none"}
            progress={resumeProgressPercent}
          />
          <HeroFavoriteButton isFavorite={isFavorite} onToggle={onToggleFavorite} />
          {menuItems.length > 0 && <HeroMenu items={menuItems} />}
        </>
      }
      body={
        <>
          <OverviewWithReadMore overview={item.overview} />
          {(item.studio_logo_url || item.studio) && (
            <div>
              <StudioMark
                studio={item.studio}
                studioLogoUrl={item.studio_logo_url}
                studioSlug={item.studio_slug}
              />
            </div>
          )}
          <ExternalIdRow item={item} />
        </>
      }
    />
  );
};

// HeroTrailer + its helpers (TRAILER_DISMISSED_KEY,
// trailersDismissedThisSession, shouldSkipTrailer, trailerEmbedURL) used
// to live inline here. They moved to ./HeroTrailer.tsx so HeroSection
// can render the same Netflix-style preview on movie detail pages
// without duplicating ~220 lines and the suppression-decision tree
// drifting between the two surfaces.

export { SeriesHero };
