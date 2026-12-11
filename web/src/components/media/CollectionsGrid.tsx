import { useState } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { useCollections } from "@/api/hooks";
import { Spinner, EmptyState } from "@/components/common";
import type { CollectionListEntry } from "@/api/types";

// Rejilla de sagas de TMDb (vista "Colecciones" de Películas). Cada póster
// lleva a /collections/:id. La búsqueda filtra aquí mismo por nombre: son
// pocas y vienen todas en una petición.

function CollectionTile({ entry }: { entry: CollectionListEntry }) {
  const [imageFailed, setImageFailed] = useState(false);
  const showPoster = !!entry.poster_url && !imageFailed;
  return (
    <Link
      to={`/collections/${encodeURIComponent(entry.id)}`}
      className="group flex flex-col gap-2 outline-none focus-visible:ring-2 focus-visible:ring-accent rounded-(--radius-lg)"
    >
      <div className="relative aspect-[2/3] overflow-hidden rounded-(--radius-lg) bg-bg-elevated ring-1 ring-border/40 transition-transform duration-300 group-hover:scale-[1.03] group-hover:ring-accent/40">
        {showPoster ? (
          <img
            src={entry.poster_url}
            alt={entry.name}
            loading="lazy"
            decoding="async"
            className="size-full object-cover"
            onError={() => setImageFailed(true)}
          />
        ) : (
          <div className="flex size-full items-center justify-center bg-gradient-to-br from-bg-elevated to-bg-card">
            <span className="text-4xl font-bold text-text-muted">
              {entry.name.charAt(0).toUpperCase()}
            </span>
          </div>
        )}
        <span className="absolute bottom-2 right-2 rounded-full bg-black/70 px-2 py-0.5 text-[11px] font-medium text-white/90">
          {entry.item_count}
        </span>
      </div>
      <p className="line-clamp-2 px-0.5 text-sm font-medium text-text-primary group-hover:text-white transition-colors">
        {entry.name}
      </p>
    </Link>
  );
}

// Sin tildes ni mayúsculas: "vengadores" encuentra "Los Vengadores".
function fold(s: string) {
  return s.normalize("NFD").replace(/\p{Diacritic}/gu, "").toLowerCase();
}

export function CollectionsGrid({ query }: { query: string }) {
  const { t } = useTranslation();
  const { data, isLoading, isError } = useCollections();

  if (isLoading) {
    return (
      <div className="flex min-h-[40vh] items-center justify-center">
        <Spinner size="lg" />
      </div>
    );
  }

  const all = data?.collections ?? [];
  if (isError || all.length === 0) {
    return (
      <div className="flex min-h-[40vh] items-center justify-center px-6">
        <EmptyState
          title={t("collections.emptyTitle")}
          description={t("collections.emptyDescription")}
        />
      </div>
    );
  }

  const q = fold(query.trim());
  const entries = q ? all.filter((e) => fold(e.name).includes(q)) : all;
  if (entries.length === 0) {
    return <p className="py-10 text-center text-sm text-text-muted">{t("collections.noResults")}</p>;
  }

  return (
    <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6">
      {entries.map((entry) => (
        <CollectionTile key={entry.id} entry={entry} />
      ))}
    </div>
  );
}
