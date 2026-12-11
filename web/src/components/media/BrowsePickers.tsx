import { useTranslation } from "react-i18next";
import { ChevronDown } from "lucide-react";
import { useGenres, useLibraries } from "@/api/hooks/media";
import { GlassMenu } from "@/components/common/GlassMenu";

// Botones "Género ▾" (y "Biblioteca ▾" si hay más de una) junto al título
// de Películas / Series, como Netflix: un menú de cristal en vez de una
// fila de etiquetas. Los géneros son los del catálogo, en el idioma de
// los metadatos, los más usados primero.

interface Props {
  type: "movie" | "series";
  genre: string;
  libraryId?: string;
  onGenre: (genre: string) => void;
  onLibrary: (libraryId: string | undefined) => void;
}

const TRIGGER =
  "inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-white/15 bg-white/[0.06] px-3.5 py-1.5 text-[13.5px] font-medium text-white/90 outline-none transition-colors hover:bg-white/12 focus-visible:ring-2 focus-visible:ring-accent";

export function BrowsePickers({
  type,
  genre,
  libraryId,
  onGenre,
  onLibrary,
}: Props) {
  const { t } = useTranslation();
  const { data: genres } = useGenres(type);
  const { data: libraries } = useLibraries({ staleTime: 60_000 });
  const contentType = type === "series" ? "shows" : "movies";
  const libs = (libraries ?? []).filter((l) => l.content_type === contentType);
  const sorted = [...(genres ?? [])].sort((a, b) => b.count - a.count);
  const selected = sorted.find(
    (g) => g.name.toLowerCase() === genre.toLowerCase(),
  );
  const library = libs.find((l) => l.id === libraryId);

  return (
    <>
      {sorted.length > 0 && (
        <GlassMenu
          label={t("filters.genre")}
          prefer="bottom"
          triggerClassName={TRIGGER}
          trigger={
            <>
              {genre ? (selected?.name ?? genre) : t("filters.genre")}
              <ChevronDown className="size-3.5 opacity-70" strokeWidth={2} />
            </>
          }
          items={[
            {
              label: t("filters.allGenres"),
              checked: !genre,
              onSelect: () => onGenre(""),
            },
            ...sorted.map((g) => ({
              label: g.name,
              checked: g === selected,
              onSelect: () => onGenre(g.name),
            })),
          ]}
        />
      )}
      {libs.length > 1 && (
        <GlassMenu
          label={t("filters.library")}
          prefer="bottom"
          triggerClassName={TRIGGER}
          trigger={
            <>
              {library?.name ?? t("filters.library")}
              <ChevronDown className="size-3.5 opacity-70" strokeWidth={2} />
            </>
          }
          items={[
            {
              label: t("filters.allLibraries"),
              checked: !libraryId,
              onSelect: () => onLibrary(undefined),
            },
            ...libs.map((l) => ({
              label: l.name,
              checked: l.id === libraryId,
              onSelect: () => onLibrary(l.id),
            })),
          ]}
        />
      )}
    </>
  );
}
