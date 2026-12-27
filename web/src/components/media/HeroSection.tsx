import { useState, useMemo } from "react";
import type { FC, ReactNode } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import type { MediaItem, MediaStream, Person } from "@/api/types";
import { thumb } from "@/utils/imageUrl";
import { HeroTrailer } from "./HeroTrailer";
import { HeroMenu } from "./HeroMenu";
import { DetailHero, HeroFavoriteButton, HeroPlayButton } from "./DetailHero";
import { HeroFacts } from "./HeroFacts";
import { TrackPickers } from "./TrackPickers";
import { useTrackChoice, type PlayChoice } from "./useTrackChoice";
import { useNowTick } from "@/hooks/useNowTick";
import { useTitleInBar } from "@/hooks/useTitleInBar";
import { useUserPreference } from "@/api/hooks";
import { TRAILERS_ENABLED_PREF_KEY } from "@/utils/playbackPrefs";
import { ExternalIdRow, OverviewWithReadMore, StudioMark } from "./heroMeta";
import { formatPremiereDate } from "@/utils/heroMeta";

// Posters are small enough (≤340px tall) that a 720px-wide variant
// covers 2x DPR comfortably — worth the bandwidth save. The hero
// backdrop, however, fills the entire viewport width on widescreen
// monitors (1920+); requesting a 1280-wide variant for it produced
// visibly upscaled, soft edges. The backdrop now uses the source
// URL directly so the browser receives the largest available
// ingest size and scales DOWN at most.
const HERO_POSTER_WIDTH = 720;

// Default vacío para `menuItems`. Constante de módulo en lugar de `= []`
// inline en la prop para que la identidad sea estable entre renders y
// el `useMemo` de filtrado no se invalide.
const NO_MENU_ITEMS: HeroMenuItem[] = [];

// ─── Menu item type ─────────────────────────────────────────────────────────

export interface HeroMenuItem {
  label: string;
  icon: ReactNode;
  onClick: () => void;
  variant?: "default" | "danger";
  disabled?: boolean;
  hint?: string;
  adminOnly?: boolean;
}

interface HeroSectionProps {
  item: MediaItem;
  /** Recibe el audio y el subtítulo elegidos en los selectores. */
  onPlay?: (choice?: PlayChoice) => void;
  /**
   * Custom label for the primary CTA. Defaults to t("common.play").
   * Used by the federation peer detail page to surface
   * "Reanudar 0:58" when there's a saved cross-peer position.
   */
  playLabel?: string;
  onToggleFavorite?: () => void;
  isFavorite?: boolean;
  menuItems?: HeroMenuItem[];
  /**
   * Cast / crew rows from ItemDetail. The hero only consumes them to
   * surface the director credit prominently below the title (Plex-
   * style "Directed by …"). MediaItem itself doesn't carry people, so
   * the page passes them through as a sibling prop. Optional —
   * federation peer detail and any caller without the detail payload
   * pass nothing and the line just doesn't render.
   */
  people?: Person[];
  /** Pistas del fichero, para la info del medio de la portada. */
  streams?: MediaStream[];
}

// Extract the headline crew credit. Movies almost always have a single
// "Director" entry; if multiple are listed (co-direction) we surface
// the first by sort_order so the line stays one row. The lookup is
// case-insensitive because the scanner has historically inserted both
// "Director" and "director" depending on TMDb's response shape.
function findDirector(people: Person[] | undefined): string | null {
  if (!people || people.length === 0) return null;
  const sorted = people.toSorted((a, b) => a.sort_order - b.sort_order);
  const director = sorted.find((p) => p.role.toLowerCase() === "director");
  return director?.name ?? null;
}

// EXTERNAL_PROVIDERS, ExternalIdRow, OverviewWithReadMore, StudioMark
// and formatPremiereDate moved to ./heroMeta so SeriesHero can render
// the same chips/markup without copy-pasting (any drift between the
// two surfaces would be hard to spot — the bits are visually
// identical even if the layout around them differs).

function formatRuntime(ticks: number | null | undefined): string | null {
  if (!ticks) return null;
  const totalMin = Math.round(ticks / 10_000_000 / 60);
  if (totalMin < 60) return `${totalMin}m`;
  const h = Math.floor(totalMin / 60);
  const m = totalMin % 60;
  return m > 0 ? `${h}h ${m}m` : `${h}h`;
}

// ─── Hero section ───────────────────────────────────────────────────────────

/**
 * HeroSection — full-bleed hero used by movies, seasons and episodes.
 *
 * Mirrors the SeriesHero layout exactly: fixed-height band that bleeds
 * up behind the sticky TopBar, vibrant left-side colour fade driven by
 * the dominant palette, content stacked vertically in a column anchored
 * to the LEFT 30-40% of the band (poster on top, title block below,
 * action buttons last). The series hero used to be a separate visual
 * language; the movie / episode hero has now been pulled into the
 * same shape so the detail surface reads consistently regardless of
 * what type of media you opened.
 *
 * Episode-specific bits inside the column: a small uppercase
 * breadcrumb above the title for "what show is this?", and an
 * "S01E03 · Title" prefix on the heading. Movies and seasons just
 * show the regular logo-or-title heading.
 */
const HeroSection: FC<HeroSectionProps> = ({
  item,
  onPlay,
  playLabel,
  onToggleFavorite,
  isFavorite = false,
  menuItems = NO_MENU_ITEMS,
  people,
  streams,
}) => {
  const { t, i18n } = useTranslation();
  const [titleEl, setTitleEl] = useState<HTMLElement | null>(null);
  useTitleInBar(titleEl, item.title);
  const duration = formatRuntime(item.duration_ticks);
  const director = useMemo(() => findDirector(people), [people]);

  // Movies in Plex render the full premiere date ("7 sept 2012")
  // whereas episodes already do this elsewhere. Falls back to the
  // bare year when there's no premiere_date row, and to nothing when
  // neither exists. Series/seasons keep year-only because their air
  // "premiere" is per-season; a single date misleads on a multi-year
  // show.
  const movieReleaseDate =
    item.type === "movie"
      ? formatPremiereDate(item.premiere_date, i18n.language)
      : null;
  // Episodes show the same localised "12 Mar 2025" full date as movies;
  // computed outside JSX so `new Date(...)` doesn't risk a hydration
  // mismatch warning under SSR-style rendering tools.
  const episodeAirDate = formatPremiereDate(item.premiere_date, i18n.language);

  // Episodes and seasons carry limited visuals on their own (episodes
  // get a still, seasons get a poster, neither gets a backdrop). The
  // backend folds the parent series' artwork into `series_*_url` so
  // the hero falls back through this chain instead of rendering an
  // empty black slab. `isSubItem` is the "this row inherits from a
  // parent series" check; movies + series themselves never inherit.
  const isEpisode = item.type === "episode";
  const isSubItem = isEpisode || item.type === "season";
  const heroBackdropUrl =
    item.backdrop_url ??
    (isSubItem ? item.series_backdrop_url : undefined) ??
    item.poster_url ??
    null;
  const heroPosterUrl = isEpisode
    ? item.series_poster_url ?? item.poster_url ?? null
    : item.poster_url ?? null;
  const logoUrl = isSubItem
    ? item.series_logo_url ?? item.logo_url ?? undefined
    : item.logo_url ?? undefined;

  // Episode title rendering: "S01E01 · Pilot" or just the title when
  // numbering is missing.
  const episodeCode =
    isEpisode && item.season_number != null && item.episode_number != null
      ? `S${String(item.season_number).padStart(2, "0")}E${String(item.episode_number).padStart(2, "0")}`
      : null;

  // Same vibrant-colour pipeline as SeriesHero: prefer the backend-
  // precomputed palette (no decode delay) and fall back to runtime
  // extraction only when the primary image was ingested before the
  // extraction code shipped. The hook is a no-op when imageUrl is null,
  // so we skip the fetch entirely on rows whose colours already arrived
  // with the response.
  // Palette extraction lives in ItemDetail.tsx now (it owns the
  // page-wide aurora + publishes `--detail-tint` for hero hooks).
  // The hero just consumes that variable via the bottom-fade and
  // the image's mask — no per-hero palette state needed here.

  // Trailer-on-hero: only movies opt-in here. Episodes have their
  // own still and series/seasons go through SeriesHero which handles
  // its own trailer. Tracked the same way as SeriesHero so the static
  // backdrop fades out the moment the iframe reveals — keeps the two
  // detail surfaces visually identical when both have a trailer
  // attached.
  const [trailerActive, setTrailerActive] = useState(false);
  const [trailersEnabled] = useUserPreference<boolean>(
    TRAILERS_ENABLED_PREF_KEY,
    true,
  );
  const showTrailer = item.type === "movie" && !!item.trailer;

  const tracks = useTrackChoice(streams);

  // "Termina a las …": ahora + lo que queda (descontando lo ya visto).
  const now = useNowTick(60_000);
  const remainingTicks =
    (item.duration_ticks ?? 0) - (item.user_data?.progress?.position_ticks ?? 0);
  const endsAt =
    remainingTicks > 0 && item.type !== "season"
      ? t("itemDetail.endsAt", {
          time: new Date(now + remainingTicks / 10_000).toLocaleTimeString(i18n.language, {
            hour: "2-digit",
            minute: "2-digit",
          }),
        })
      : null;

  const dateLabel =
    (isEpisode ? episodeAirDate : movieReleaseDate) ??
    (item.year != null ? String(item.year) : null);

  return (
    <DetailHero
      backdropUrl={heroBackdropUrl}
      // Episodios: el póster de la serie junto a una imagen apaisada
      // del episodio sobraba.
      posterUrl={
        heroPosterUrl && !isEpisode
          ? (thumb(heroPosterUrl, HERO_POSTER_WIDTH) ?? heroPosterUrl)
          : null
      }
      posterAlt={item.title}
      backdropHidden={trailerActive}
      trailer={
        showTrailer &&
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
          {/* Episodios: la serie encima, para saber de qué va. */}
          {isEpisode && item.series_title && (
            <p className="text-sm font-semibold uppercase tracking-wider text-white/70">
              {item.series_title}
            </p>
          )}
          {!isEpisode && logoUrl ? (
            <img
              ref={setTitleEl}
              src={logoUrl}
              alt={item.title}
              className="max-h-[72px] w-auto max-w-[80%] object-contain drop-shadow-lg md:max-h-[96px] md:max-w-full md:object-left"
            />
          ) : (
            <h1 ref={setTitleEl} className="text-3xl font-bold text-white drop-shadow-lg md:text-5xl">
              {episodeCode ? (
                <>
                  <span className="text-white/70">{episodeCode}</span>
                  <span className="px-2 text-white/50">·</span>
                  {item.title}
                </>
              ) : (
                item.title
              )}
            </h1>
          )}
          {!isEpisode && item.tagline && (
            <p className="text-sm italic text-white/75 drop-shadow-md">{item.tagline}</p>
          )}
        </>
      }
      facts={
        <HeroFacts
          date={dateLabel}
          duration={duration}
          rating={item.community_rating}
          contentRating={item.content_rating}
          genres={item.genres}
          streams={streams}
          endsAt={endsAt}
        />
      }
      actions={
        <>
          {/* Envuelto para no pasar el evento como `targetId` a
              handlePlay (montaría la URL con "[object Object]"). */}
          <HeroPlayButton onClick={() => onPlay?.(tracks.choice)} label={playLabel ?? t("common.play")} />
          {onToggleFavorite && (
            <HeroFavoriteButton isFavorite={isFavorite} onToggle={onToggleFavorite} />
          )}
          {menuItems.length > 0 && <HeroMenu items={menuItems} />}
        </>
      }
      pickers={<TrackPickers {...tracks} />}
      body={
        <>
          <OverviewWithReadMore overview={item.overview} />
          {/* Créditos: dirección, saga y estudio, juntos y al final. */}
          {item.type === "movie" && director && (
            <p className="text-sm text-white/85">
              {t("itemDetail.directedBy", { name: director })}
            </p>
          )}
          {item.type === "movie" && item.collection && (
            <p className="text-sm text-white/85">
              <span className="text-white/60">{t("collectionDetail.partOf")}:</span>{" "}
              <Link
                to={`/collections/${encodeURIComponent(item.collection.id)}`}
                className="rounded font-medium text-accent outline-none hover:underline focus-visible:ring-2 focus-visible:ring-accent"
              >
                {item.collection.name}
              </Link>
            </p>
          )}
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

export { HeroSection };
