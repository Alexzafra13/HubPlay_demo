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
import { MediaGrid } from "@/components/media";
import { useVibrantColors } from "@/hooks/useVibrantColors";
import { useAuthStore } from "@/store/auth";
import { buildAuroraStyle } from "./itemDetail/aurora";
import { formatRuntime, sagaTarget, toMediaItem, yearRange } from "./collectionInfo";

// /collections/:id — la saga con la misma portada que las fichas de
// películas y series (fondo, póster, color de la página, reproducir) y
// sus carátulas en orden de estreno, con la tarjeta de Películas.

export default function CollectionDetail() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { id } = useParams<{ id: string }>();
  const { data: collection, isLoading, isError } = useCollection(id ?? "");
  const isAdmin = useAuthStore((s) => s.user?.role === "admin");
  const [imagesOpen, setImagesOpen] = useState(false);

  const items = useMemo(() => collection?.items ?? [], [collection]);
  const cards = useMemo(() => items.map(toMediaItem), [items]);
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

      <section className="flex flex-col gap-4 px-6 pb-10 pt-2 sm:px-10 lg:px-16">
        <h2 className="text-xl font-semibold text-text-primary">{t("collectionDetail.movies")}</h2>
        <MediaGrid items={cards} loading={false} emptyMessage={t("collectionDetail.noItems")} />
      </section>

      {isAdmin && imagesOpen && (
        <CollectionImageEditor isOpen={imagesOpen} onClose={() => setImagesOpen(false)} collection={collection} />
      )}
    </div>
  );
}
