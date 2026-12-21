import { useMemo, useState } from "react";
import { useNavigate, useParams } from "react-router";
import { useTranslation } from "react-i18next";
import { ImageIcon } from "lucide-react";
import { useCollection } from "@/api/hooks";
import { Spinner, EmptyState } from "@/components/common";
import { CollectionImageEditor } from "@/components/CollectionImageEditor";
import { DetailHero, HeroPlayButton } from "@/components/media/DetailHero";
import { HeroFacts } from "@/components/media/HeroFacts";
import { HeroMenu } from "@/components/media/HeroMenu";
import { OverviewWithReadMore } from "@/components/media/heroMeta";
import { useVibrantColors } from "@/hooks/useVibrantColors";
import { useAuthStore } from "@/store/auth";
import { thumb } from "@/utils/imageUrl";
import type { CollectionItem } from "@/api/types";
import { buildAuroraStyle } from "./itemDetail/aurora";
import { formatRuntime, sagaTarget, yearRange } from "./collectionInfo";

// /collections/:id — la saga con la misma portada que las fichas de
// películas y series (fondo, póster, color de la página, reproducir) y
// sus películas en lista, como los episodios, en orden de estreno.

const ROW_THUMB_WIDTH = 720;

function MovieRow({ item, index, onOpen, onPlay }: {
  item: CollectionItem;
  index: number;
  onOpen: () => void;
  onPlay: () => void;
}) {
  const { t } = useTranslation();
  const still = item.backdrop_url ?? item.poster_url;
  const runtime = formatRuntime(item.duration_ticks);
  const progress =
    item.duration_ticks && item.position_ticks ? (item.position_ticks / item.duration_ticks) * 100 : 0;
  return (
    <div className="group flex w-full gap-3 rounded-(--radius-lg) p-2 transition-colors hover:bg-white/5 sm:gap-4">
      {/* La imagen reproduce; el resto abre la ficha. */}
      <button
        type="button"
        onClick={onPlay}
        aria-label={`${t("common.play")}: ${item.title}`}
        className="relative aspect-video w-[44%] shrink-0 cursor-pointer overflow-hidden rounded-(--radius-md) bg-white/5 outline-none focus-visible:ring-2 focus-visible:ring-accent sm:w-[260px] lg:w-[320px]"
      >
        {still ? (
          <img
            src={thumb(still, ROW_THUMB_WIDTH) ?? still}
            alt=""
            loading="lazy"
            className="size-full object-cover transition-transform duration-300 group-hover:scale-[1.03]"
          />
        ) : (
          <span className="flex size-full items-center justify-center text-2xl font-bold text-text-muted">
            {item.title.charAt(0).toUpperCase()}
          </span>
        )}
        <span className="absolute inset-0 flex items-center justify-center bg-black/25 transition-colors group-hover:bg-black/45">
          <span className="flex size-11 items-center justify-center rounded-full bg-white/20 backdrop-blur-sm">
            <svg className="size-5 text-white" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
              <path d="M8 5v14l11-7z" />
            </svg>
          </span>
        </span>
        {item.played ? (
          <span className="absolute right-1.5 top-1.5 flex size-6 items-center justify-center rounded-full bg-accent text-white shadow">
            <svg className="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={3} aria-label={t("posterCard.watched")}>
              <path strokeLinecap="round" strokeLinejoin="round" d="M5 13l4 4L19 7" />
            </svg>
          </span>
        ) : (
          progress > 0 && (
            <span className="absolute inset-x-0 bottom-0 h-1 bg-black/40">
              <span className="block h-full bg-accent" style={{ width: `${Math.min(100, progress)}%` }} />
            </span>
          )
        )}
      </button>

      <button
        type="button"
        onClick={onOpen}
        className="flex min-w-0 flex-1 cursor-pointer flex-col gap-1.5 rounded-(--radius-sm) text-left outline-none focus-visible:ring-2 focus-visible:ring-accent"
      >
        <h3 className="line-clamp-2 text-base font-semibold text-text-primary sm:text-lg">
          {index + 1}. {item.title}
        </h3>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-text-secondary">
          {item.year != null && <span>{item.year}</span>}
          {runtime && <span>{runtime}</span>}
          {item.community_rating != null && (
            <span className="inline-flex items-center gap-0.5 text-amber-400">
              <svg className="size-3" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
                <path d="M12 2l3.09 6.26L22 9.27l-5 4.87 1.18 6.88L12 17.77l-6.18 3.25L7 14.14 2 9.27l6.91-1.01L12 2z" />
              </svg>
              {item.community_rating.toFixed(1)}
            </span>
          )}
        </div>
        {item.overview && (
          <p className="line-clamp-2 text-sm leading-relaxed text-text-secondary sm:line-clamp-3">{item.overview}</p>
        )}
      </button>
    </div>
  );
}

export default function CollectionDetail() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { id } = useParams<{ id: string }>();
  const { data: collection, isLoading, isError } = useCollection(id ?? "");
  const isAdmin = useAuthStore((s) => s.user?.role === "admin");
  const [imagesOpen, setImagesOpen] = useState(false);

  const items = useMemo(() => collection?.items ?? [], [collection]);
  // El color sale del fondo de una de sus películas: la imagen de la
  // saga viene de TMDb (otro origen) y no se puede leer.
  const paletteSource = items.find((i) => i.backdrop_url)?.backdrop_url ?? items[0]?.poster_url ?? null;
  const palette = useVibrantColors(paletteSource);

  if (isLoading) {
    return (
      <div className="flex min-h-[60vh] items-center justify-center">
        <Spinner size="lg" />
      </div>
    );
  }

  if (isError || !collection) {
    return (
      <div className="flex min-h-[60vh] items-center justify-center">
        <EmptyState
          title={t("collectionDetail.notFoundTitle")}
          description={t("collectionDetail.notFoundDescription")}
        />
      </div>
    );
  }

  const { detailStyle, auroraBackground } = buildAuroraStyle({
    vibrant: palette.vibrant ?? undefined,
    muted: palette.muted ?? undefined,
    darkVibrant: palette.darkVibrant ?? undefined,
    lightVibrant: palette.lightVibrant ?? undefined,
    lightMuted: palette.lightMuted ?? undefined,
  });

  const target = sagaTarget(items);
  const watched = items.filter((i) => i.played).length;
  const totalTicks = items.reduce((sum, i) => sum + (i.duration_ticks ?? 0), 0);
  const rated = items.flatMap((i) => (i.community_rating ? [i.community_rating] : []));
  const avgRating = rated.length > 0 ? rated.reduce((a, b) => a + b, 0) / rated.length : null;
  const openMovie = (movieId: string, play = false) =>
    navigate(`/movies/${movieId}${play ? "?play=1" : ""}`);

  const playLabel =
    target?.kind === "continue"
      ? t("collectionDetail.continue", { title: target.item.title })
      : target?.kind === "next"
        ? t("collectionDetail.next", { title: target.item.title })
        : t("common.play");

  return (
    <div
      className="-mx-4 -mb-4 flex min-h-viewport flex-col md:-mx-6 md:-mb-6"
      style={auroraBackground ? { ...detailStyle, ...auroraBackground } : detailStyle}
    >
      <DetailHero
        backdropUrl={collection.backdrop_url ?? items.find((i) => i.backdrop_url)?.backdrop_url ?? null}
        posterUrl={collection.poster_url ?? null}
        posterAlt={collection.name}
        title={
          <>
            <p className="text-xs font-semibold uppercase tracking-[0.18em] text-white/70">
              {t("collectionDetail.kind")}
            </p>
            <h1 className="text-3xl font-bold text-white drop-shadow-lg md:text-5xl">{collection.name}</h1>
          </>
        }
        facts={
          <HeroFacts
            date={yearRange(items)}
            duration={formatRuntime(totalTicks)}
            rating={avgRating}
            extra={
              items.length > 0 && (
                <span>
                  {watched > 0
                    ? t("collectionDetail.watchedOf", { watched, count: items.length })
                    : t("collectionDetail.titlesCount", { count: items.length })}
                </span>
              )
            }
          />
        }
        actions={
          <>
            {target && (
              <HeroPlayButton
                onClick={() => openMovie(target.item.id, true)}
                label={<span className="truncate">{playLabel}</span>}
                progress={items.length > 0 && watched > 0 ? (watched / items.length) * 100 : null}
              />
            )}
            {isAdmin && (
              <HeroMenu
                items={[
                  {
                    label: t("collectionImage.menuLabel"),
                    icon: <ImageIcon className="size-4" />,
                    onClick: () => setImagesOpen(true),
                  },
                ]}
              />
            )}
          </>
        }
        body={<OverviewWithReadMore overview={collection.overview} />}
      />

      <section className="flex flex-col gap-3 px-4 pb-10 pt-2 sm:px-8 lg:px-14">
        <h2 className="px-2 text-xl font-semibold text-text-primary">{t("collectionDetail.movies")}</h2>
        {items.length === 0 ? (
          <p className="px-2 text-sm text-text-muted">{t("collectionDetail.noItems")}</p>
        ) : (
          <div className="flex flex-col gap-1">
            {items.map((item, i) => (
              <MovieRow
                key={item.id}
                item={item}
                index={i}
                onOpen={() => openMovie(item.id)}
                onPlay={() => openMovie(item.id, true)}
              />
            ))}
          </div>
        )}
      </section>

      {isAdmin && imagesOpen && (
        <CollectionImageEditor isOpen={imagesOpen} onClose={() => setImagesOpen(false)} collection={collection} />
      )}
    </div>
  );
}
