import { useCallback, useEffect, useMemo, useRef } from "react";
import { useParams, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { ListVideo } from "lucide-react";
import { useOnlineHome, useOnlineListPages } from "@/api/hooks";
import { EmptyState, Skeleton, Spinner } from "@/components/common";
import { GlassSelect } from "@/components/common/GlassSelect";
import { OnlineCard } from "@/components/online";
import { useListTitle } from "@/components/online/onlineList";

// Las mismas columnas que la biblioteca (MediaGrid): 2 en el móvil.
const GRID = "grid grid-cols-2 gap-3 sm:grid-cols-3 sm:gap-4 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6";

// "Ver todo" de una lista de un add-on (/online/list/:addon/:type/:id).
// El género vive en ?genre= para que "Atrás" vuelva al mismo filtro.
export default function OnlineListPage() {
  const { t } = useTranslation();
  const { addon = "", type = "", id = "" } = useParams();
  const [params, setParams] = useSearchParams();
  const genre = params.get("genre") ?? "";
  const home = useOnlineHome();
  const list = home.data?.lists.find((l) => l.addon === addon && l.type === type && l.id === id);
  const title = useListTitle(list ?? { name: "", type: type === "series" ? "series" : "movie", addon });
  const pages = useOnlineListPages({ addon, type, id }, genre);
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = pages;

  const items = useMemo(() => pages.data?.pages.flatMap((p) => p.items) ?? [], [pages.data]);

  const observerRef = useRef<IntersectionObserver | null>(null);
  const sentinelRef = useCallback(
    (node: HTMLDivElement | null) => {
      observerRef.current?.disconnect();
      if (!node || !hasNextPage || isFetchingNextPage) return;
      observerRef.current = new IntersectionObserver(
        (entries) => {
          if (entries[0].isIntersecting) void fetchNextPage();
        },
        { rootMargin: "400px" },
      );
      observerRef.current.observe(node);
    },
    [hasNextPage, isFetchingNextPage, fetchNextPage],
  );
  useEffect(() => () => observerRef.current?.disconnect(), []);

  const setGenre = (v: string) => {
    const next = new URLSearchParams(params);
    if (v) next.set("genre", v);
    else next.delete("genre");
    setParams(next, { replace: true });
  };

  if (home.data && !list) {
    return (
      <div className="px-4 py-6 sm:px-10 sm:py-8">
        <EmptyState
          title={t("online.listGone", { defaultValue: "Esta lista ya no está" })}
          description={t("online.listGoneDesc", { defaultValue: "El add-on que la daba no responde o se ha quitado." })}
          icon={<ListVideo strokeWidth={1.5} />}
        />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-5 px-4 py-6 sm:px-10 sm:py-8">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="min-w-0">
          <h1 className="truncate text-2xl font-semibold text-text-primary sm:text-3xl">{list ? title : " "}</h1>
          {list && <p className="mt-1 text-sm text-white/50">{list.addon_name}</p>}
        </div>
        {list && list.genres.length > 0 && (
          <GlassSelect
            value={genre}
            onChange={setGenre}
            label={t("online.genre", { defaultValue: "Género" })}
            options={[
              { value: "", label: t("online.allGenres", { defaultValue: "Todos los géneros" }) },
              ...list.genres.map((g) => ({ value: g, label: g })),
            ]}
          />
        )}
      </div>

      {pages.isError ? (
        <EmptyState
          title={t("online.listError", { defaultValue: "La lista no responde" })}
          description={t("archive.errorDesc", { defaultValue: "Los catálogos no responden. Prueba en un rato." })}
          icon={<ListVideo strokeWidth={1.5} />}
        />
      ) : !pages.data ? (
        <ul className={GRID} aria-busy>
          {Array.from({ length: 14 }, (_, i) => (
            <li key={i}>
              <Skeleton variant="rectangular" className="aspect-[2/3] w-full rounded-lg" />
            </li>
          ))}
        </ul>
      ) : items.length === 0 && !hasNextPage ? (
        <EmptyState
          title={t("online.listEmpty", { defaultValue: "Nada que ver aquí" })}
          description={t("online.listEmptyDesc", { defaultValue: "Ningún título de esta lista tiene fuente ahora mismo." })}
          icon={<ListVideo strokeWidth={1.5} />}
        />
      ) : (
        <>
          <ul className={GRID}>
            {items.map((it) => (
              <li key={`${it.type}:${it.id}`}>
                <OnlineCard title={it} />
              </li>
            ))}
          </ul>
          {/* Una página puede quedar vacía tras quitar lo que no tiene
              fuente: el centinela sigue a la vista y pide la siguiente. */}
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
