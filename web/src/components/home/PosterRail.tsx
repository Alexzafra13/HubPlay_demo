import type { MediaItem } from "@/api/types";
import { Skeleton } from "@/components/common";
import { PosterCard } from "@/components/media";
import { HomeRail } from "./HomeRail";
import { POSTER_ITEM } from "./railSizes";

/** Una fila de carátulas; sin nada que enseñar no se pinta. */
export function PosterRail({ title, items, isLoading }: { title: string; items: MediaItem[]; isLoading: boolean }) {
  if (!isLoading && items.length === 0) return null;
  return (
    <HomeRail title={title}>
      {isLoading ? (
        <PosterSkeletons />
      ) : (
        items.map((item) => (
          <div key={item.id} className={POSTER_ITEM}>
            <PosterCard item={item} />
          </div>
        ))
      )}
    </HomeRail>
  );
}

export function PosterSkeletons() {
  return Array.from({ length: 7 }, (_, i) => (
    <div key={i} className={POSTER_ITEM}>
      <Skeleton variant="rectangular" className="aspect-[2/3] w-full rounded-lg" />
      <Skeleton variant="text" width="80%" className="mt-2" />
    </div>
  ));
}
