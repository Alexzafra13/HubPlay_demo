import { useMemo, useRef, useCallback, useEffect } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { useInfiniteItems } from "@/api/hooks";
import { Spinner } from "@/components/common";
import { MediaGrid } from "@/components/media";
import { BrowseHeader } from "@/components/media/BrowseHeader";
import { BrowseViewSwitch } from "@/components/media/BrowseViewSwitch";
import { CollectionsGrid } from "@/components/media/CollectionsGrid";
import { useDebounce } from "@/hooks/useDebounce";

type BrowseType = "movie" | "series";
type View = "items" | "collections";

interface MediaBrowseProps {
  type: BrowseType;
}

const I18N_NS: Record<BrowseType, "movies" | "series"> = {
  movie: "movies",
  series: "series",
};

// Películas / Series: título, lupa que busca en la propia sección y, en
// Películas, el selector Películas | Colecciones. Sin género, orden ni
// filtros (preferencia del usuario: pantalla limpia, estilo Apple TV); la
// rejilla va siempre por título. Búsqueda y vista viven en la URL (`?q=`,
// `?view=collections`) para que el botón atrás las conserve.
export default function MediaBrowse({ type }: MediaBrowseProps) {
  const { t } = useTranslation();
  const ns = I18N_NS[type];

  const [searchParams, setSearchParams] = useSearchParams();
  const query = searchParams.get("q") ?? "";
  const view: View = type === "movie" && searchParams.get("view") === "collections" ? "collections" : "items";
  // Enlaces antiguos con `?library_id=` siguen filtrando por biblioteca.
  const libraryId = searchParams.get("library_id") ?? undefined;
  const search = useDebounce(query.trim(), 250);

  const { data, isLoading, fetchNextPage, hasNextPage, isFetchingNextPage } =
    useInfiniteItems(
      {
        type,
        library_id: libraryId,
        q: search || undefined,
      },
      { enabled: view === "items" },
    );

  const items = useMemo(
    () => data?.pages.flatMap((page) => page.items) ?? [],
    [data],
  );

  const observerRef = useRef<IntersectionObserver | null>(null);
  const sentinelRef = useCallback(
    (node: HTMLDivElement | null) => {
      if (observerRef.current) observerRef.current.disconnect();
      if (!node || !hasNextPage || isFetchingNextPage) return;

      observerRef.current = new IntersectionObserver(
        (entries) => {
          if (entries[0].isIntersecting && hasNextPage) {
            void fetchNextPage();
          }
        },
        { rootMargin: "400px" },
      );
      observerRef.current.observe(node);
    },
    [hasNextPage, isFetchingNextPage, fetchNextPage],
  );

  useEffect(() => {
    return () => observerRef.current?.disconnect();
  }, []);

  const setParam = (key: string, value: string) => {
    const updated = new URLSearchParams(searchParams);
    if (value) updated.set(key, value);
    else updated.delete(key);
    setSearchParams(updated, { replace: true });
  };

  const placeholder =
    view === "collections" ? t("collections.searchPlaceholder") : t(`${ns}.searchPlaceholder`);

  return (
    <div className="flex flex-col gap-5 px-4 py-6 sm:px-10 sm:py-8">
      <div className="flex flex-col gap-4">
        <BrowseHeader
          title={t(`${ns}.title`)}
          query={query}
          placeholder={placeholder}
          onQuery={(q) => setParam("q", q)}
        />
        {type === "movie" && (
          <BrowseViewSwitch
            label={t("browse.view")}
            value={view}
            onChange={(v) => setParam("view", v === "collections" ? v : "")}
            options={[
              { value: "items", label: t("movies.title") },
              { value: "collections", label: t("collections.title") },
            ]}
          />
        )}
      </div>

      {view === "collections" ? (
        <CollectionsGrid query={search} />
      ) : (
        <>
          <MediaGrid
            items={items}
            loading={isLoading}
            emptyMessage={t(`${ns}.noResults`)}
          />
          <div ref={sentinelRef} className="h-1" />
          {isFetchingNextPage && (
            <div className="flex justify-center py-4">
              <Spinner size="md" />
            </div>
          )}
        </>
      )}
    </div>
  );
}
