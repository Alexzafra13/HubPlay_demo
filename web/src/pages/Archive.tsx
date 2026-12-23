import { useRef } from "react";
import { useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { Search as SearchIcon, X } from "lucide-react";
import { useOnlineHome, useOnlineSearch } from "@/api/hooks";
import type { OnlineTitle } from "@/api/types";
import { EmptyState, Skeleton } from "@/components/common";
import { OnlineCard } from "@/components/online";
import { useDebounce } from "@/hooks/useDebounce";
import { useVibrantColors } from "@/hooks/useVibrantColors";

// Las mismas columnas que la biblioteca (MediaGrid): 2 en el móvil.
const GRID = "grid grid-cols-2 gap-3 sm:grid-cols-3 sm:gap-4 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6";

function SkeletonGrid() {
  return (
    <ul className={GRID} aria-busy>
      {Array.from({ length: 14 }, (_, i) => (
        <li key={i}>
          <Skeleton variant="rectangular" className="aspect-[2/3] w-full rounded-lg" />
        </li>
      ))}
    </ul>
  );
}

function TitleGrid({ items, dim = false }: { items: OnlineTitle[]; dim?: boolean }) {
  return (
    <ul className={`${GRID} transition-opacity ${dim ? "opacity-60" : ""}`}>
      {items.map((it) => (
        <li key={`${it.type}:${it.id}`}>
          <OnlineCard title={it} />
        </li>
      ))}
    </ul>
  );
}

// Descubrir: busca en los catálogos de los add-ons (Cinemeta y los que se
// añadan), como Stremio: lo que existe; si se puede ver se sabe al abrir
// la ficha. Sin texto enseña las tendencias, no una pantalla vacía. El
// texto vive en ?q= para que "Atrás" vuelva a los resultados.
export default function Archive() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const query = params.get("q") ?? "";
  // 600 ms: con menos, cada pausa al teclear lanzaba otra búsqueda.
  const search = useDebounce(query.trim(), 600);
  const { data, isFetching, isError } = useOnlineSearch(search);
  const home = useOnlineHome();
  const trending = home.data?.rails.find((r) => r.id === "trending") ?? home.data?.rails[0];
  const inputRef = useRef<HTMLInputElement>(null);

  // El halo de arriba toma el color de lo primero que se ve, como el
  // fondo de las fichas.
  const lead = search ? data?.[0] : trending?.items[0];
  const palette = useVibrantColors(lead?.backdrop_url ?? lead?.poster_url ?? null);
  const glow = palette.darkVibrant ?? palette.vibrant ?? palette.muted;

  const setQuery = (v: string) => {
    const next = new URLSearchParams(params);
    if (v) next.set("q", v);
    else next.delete("q");
    setParams(next, { replace: true });
  };

  return (
    <div className="relative isolate -mx-4 flex flex-col gap-8 px-4 pb-10 sm:px-10 md:-mx-6">
      {/* Halo de color detrás del buscador; se funde con la página. */}
      <div
        aria-hidden
        className="pointer-events-none absolute inset-x-0 -top-[var(--topbar-height)] -z-10 h-[520px] opacity-60 transition-[background] duration-700"
        style={{
          background: glow
            ? `radial-gradient(ellipse 70% 60% at 50% 0%, ${glow}, transparent 75%)`
            : "radial-gradient(ellipse 70% 60% at 50% 0%, color-mix(in oklab, var(--color-accent) 22%, transparent), transparent 75%)",
        }}
      />

      <header className="flex flex-col items-center gap-3 pt-6 text-center sm:pt-12">
        <h1 className="text-3xl font-bold tracking-tight text-white sm:text-5xl">{t("archive.title")}</h1>
        <p className="max-w-md text-sm text-white/60 sm:text-base">
          {t("archive.subtitle", { defaultValue: "Películas y series de los catálogos online" })}
        </p>
        <label className="relative mt-3 flex w-full max-w-2xl items-center">
          <span className="sr-only">{t("archive.searchLabel", { defaultValue: "Buscar" })}</span>
          <SearchIcon className="pointer-events-none absolute left-5 z-10 size-5 text-white/60" aria-hidden />
          <input
            ref={inputRef}
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("archive.searchPlaceholder", { defaultValue: "Películas y series…" })}
            autoFocus
            enterKeyHint="search"
            className="h-14 w-full appearance-none rounded-full bg-white/[0.08] pr-14 pl-14 text-base text-white shadow-2xl shadow-black/30 ring-1 ring-white/15 outline-none backdrop-blur-xl transition-[background,box-shadow] ring-inset placeholder:text-white/40 focus-visible:rounded-full! focus-visible:bg-white/[0.12] focus-visible:ring-2 focus-visible:ring-accent/70 [&::-webkit-search-cancel-button]:hidden"
          />
          {query && (
            <button
              type="button"
              onClick={() => {
                setQuery("");
                inputRef.current?.focus();
              }}
              aria-label={t("archive.clear", { defaultValue: "Borrar" })}
              className="absolute right-3 z-10 flex size-9 items-center justify-center rounded-full text-white/60 transition-colors hover:bg-white/10 hover:text-white"
            >
              <X className="size-4" aria-hidden />
            </button>
          )}
        </label>
      </header>

      {!search ? (
        // Sin buscar: lo que está de moda, para no empezar en blanco.
        home.isLoading ? (
          <SkeletonGrid />
        ) : trending && trending.items.length > 0 ? (
          <section className="flex flex-col gap-4">
            <h2 className="text-lg font-semibold text-white">
              {t("online.railTrending", { defaultValue: "Tendencias" })}
            </h2>
            <TitleGrid items={trending.items} />
          </section>
        ) : (
          <EmptyState
            title={t("archive.idleTitle", { defaultValue: "Busca algo que ver" })}
            description={t("archive.idleDesc", {
              defaultValue: "Busca en los catálogos online. Lo que ya tienes sale marcado como tuyo.",
            })}
            icon={<SearchIcon strokeWidth={1.5} />}
          />
        )
      ) : isError ? (
        <EmptyState
          title={t("archive.errorTitle", { defaultValue: "No se pudo buscar" })}
          description={t("archive.errorDesc", { defaultValue: "Los catálogos no responden. Prueba en un rato." })}
          icon={<SearchIcon strokeWidth={1.5} />}
        />
      ) : !data ? (
        <SkeletonGrid />
      ) : data.length === 0 && !isFetching ? (
        <EmptyState
          title={t("archive.noResultsTitle", { defaultValue: "Sin resultados" })}
          description={t("archive.noResultsDesc", {
            defaultValue: "Ningún catálogo tiene ese título. Prueba con otro.",
          })}
          icon={<SearchIcon strokeWidth={1.5} />}
        />
      ) : (
        <section className="flex flex-col gap-4">
          <h2 className="text-sm text-white/60" aria-live="polite">
            {t("archive.resultsFor", { count: data.length, q: search, defaultValue: `${data.length} resultados` })}
          </h2>
          <TitleGrid items={data} dim={isFetching} />
        </section>
      )}
    </div>
  );
}
