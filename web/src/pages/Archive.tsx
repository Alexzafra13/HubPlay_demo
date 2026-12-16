import { useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { Search as SearchIcon } from "lucide-react";
import { useOnlineSearch } from "@/api/hooks";
import { EmptyState, Skeleton } from "@/components/common";
import { OnlineCard } from "@/components/online";
import { useDebounce } from "@/hooks/useDebounce";

const GRID = "grid grid-cols-3 gap-3 sm:grid-cols-4 md:grid-cols-5 lg:grid-cols-6 xl:grid-cols-7";

// Descubrir: busca en los catálogos de los add-ons (Cinemeta y los que se
// añadan). El texto vive en ?q= para que "Atrás" vuelva a los resultados.
export default function Archive() {
  const { t } = useTranslation();
  const [params, setParams] = useSearchParams();
  const query = params.get("q") ?? "";
  // 600 ms: con menos, cada pausa al teclear lanzaba otra búsqueda.
  const search = useDebounce(query.trim(), 600);
  // Lo que existe en los catálogos (como Stremio); si se puede ver se sabe
  // al abrirlo. El servidor ya quita lo que sabe que no tiene fuente.
  const { data, isFetching, isError } = useOnlineSearch(search);

  const setQuery = (v: string) => {
    const next = new URLSearchParams(params);
    if (v) next.set("q", v);
    else next.delete("q");
    setParams(next, { replace: true });
  };

  return (
    <div className="flex flex-col gap-5 px-4 py-6 sm:px-10 sm:py-8">
      <h1 className="text-2xl font-semibold text-text-primary sm:text-3xl">{t("archive.title")}</h1>
      <label className="relative flex w-full items-center sm:max-w-md">
        <span className="sr-only">{t("archive.searchLabel", { defaultValue: "Buscar" })}</span>
        <SearchIcon className="pointer-events-none absolute left-4 size-4 text-white/60" aria-hidden />
        <input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={t("archive.searchPlaceholder", { defaultValue: "Películas y series…" })}
          autoFocus
          enterKeyHint="search"
          className="h-11 w-full appearance-none rounded-full bg-white/[0.08] pr-4 pl-11 text-[15px] text-white ring-1 ring-white/10 outline-none ring-inset placeholder:text-white/40 focus-visible:rounded-full! focus-visible:bg-white/[0.12]"
        />
      </label>

      {!search ? (
        <EmptyState
          title={t("archive.idleTitle", { defaultValue: "Busca algo que ver" })}
          description={t("archive.idleDesc", {
            defaultValue: "Busca en los catálogos online. Lo que ya tienes sale marcado como tuyo.",
          })}
          icon={<SearchIcon strokeWidth={1.5} />}
        />
      ) : isError ? (
        <EmptyState
          title={t("archive.errorTitle", { defaultValue: "No se pudo buscar" })}
          description={t("archive.errorDesc", { defaultValue: "Los catálogos no responden. Prueba en un rato." })}
          icon={<SearchIcon strokeWidth={1.5} />}
        />
      ) : !data ? (
        <ul className={GRID} aria-busy>
          {Array.from({ length: 14 }, (_, i) => (
            <li key={i}>
              <Skeleton variant="rectangular" className="aspect-[2/3] w-full rounded-lg" />
            </li>
          ))}
        </ul>
      ) : data.length === 0 && !isFetching ? (
        <EmptyState
          title={t("archive.noResultsTitle", { defaultValue: "Sin resultados" })}
          description={t("archive.noResultsDesc", {
            defaultValue: "Ningún catálogo tiene ese título. Prueba con otro.",
          })}
          icon={<SearchIcon strokeWidth={1.5} />}
        />
      ) : (
        <ul className={`${GRID} transition-opacity ${isFetching ? "opacity-60" : ""}`}>
          {data.map((it) => (
            <li key={`${it.type}:${it.id}`}>
              <OnlineCard title={it} />
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
