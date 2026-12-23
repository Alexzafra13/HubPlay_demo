import type { FC, ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { HubGlass } from "@/components/liquid-glass/HubGlass";

// Esqueleto común de la portada de las fichas (películas, temporadas,
// episodios y series), para que las dos portadas no se separen.
//
// Móvil: el fondo es una franja arriba en 16:9, la proporción de las
// imágenes de TMDb (más alta recortaba los lados y el título que traen
// pintado); se funde con la página y todo el texto va DEBAJO, sobre el
// color de la página: con un fondo claro el texto encima no se leía.
// Título y datos centrados; botones a lo ancho.
//
// Escritorio: fondo a la derecha fundido hacia la izquierda, con una
// sombra a la izquierda para que el texto se lea sobre cualquier imagen;
// póster a la izquierda y la información a su lado, apoyados abajo. El
// fondo se recorta por el centro: pegado a la derecha cortaba al
// protagonista, que suele estar en medio.

const BACKDROP_MASK_MOBILE = "linear-gradient(to bottom, black 60%, rgba(0,0,0,0.4) 85%, transparent 100%)";
const BACKDROP_MASK_DESKTOP =
  "linear-gradient(to right, transparent 0%, rgba(0,0,0,0.5) 12%, black 35%), linear-gradient(to bottom, black 55%, rgba(0,0,0,0.2) 92%, transparent 100%)";

// La sombra también se funde por abajo: si no, se veía su borde.
const SCRIM_MASK = "linear-gradient(to bottom, black 60%, transparent)";

interface DetailHeroProps {
  backdropUrl: string | null;
  /** Póster al lado de la información; solo en escritorio. */
  posterUrl?: string | null;
  posterAlt: string;
  /** El tráiler (HeroTrailer) va encima del fondo. */
  trailer?: ReactNode;
  /** Mientras se ve el tráiler el fondo se desvanece. */
  backdropHidden?: boolean;
  /** Título (logo o h1) con lo que vaya pegado a él. */
  title: ReactNode;
  /** Fecha, duración, nota, géneros e info del medio. */
  facts: ReactNode;
  actions: ReactNode;
  /** Selectores de audio y subtítulos, bajo los botones. */
  pickers?: ReactNode;
  /** Sinopsis, créditos y enlaces externos. */
  body: ReactNode;
}

export const DetailHero: FC<DetailHeroProps> = ({
  backdropUrl,
  posterUrl,
  posterAlt,
  trailer,
  backdropHidden = false,
  title,
  facts,
  actions,
  pickers,
  body,
}) => (
  <section
    className="relative overflow-hidden"
    // Sube por detrás de la barra de arriba para que el fondo llegue
    // al borde superior de la pantalla.
    style={{ marginTop: "calc(var(--topbar-height) * -1)" }}
  >
    <div className="absolute inset-x-0 top-0 h-[min(56.25vw,460px)] md:inset-y-0 md:h-auto">
      {backdropUrl ? (
        <>
          <img
            src={backdropUrl}
            alt=""
            loading="eager"
            className={`absolute inset-0 size-full object-cover transition-opacity duration-700 md:hidden ${backdropHidden ? "opacity-0" : "opacity-100"}`}
            style={{ objectPosition: "center top", maskImage: BACKDROP_MASK_MOBILE, WebkitMaskImage: BACKDROP_MASK_MOBILE }}
          />
          <img
            src={backdropUrl}
            alt=""
            loading="eager"
            className={`absolute inset-y-0 right-0 hidden h-full w-4/5 object-cover transition-opacity duration-700 md:block lg:w-2/3 ${backdropHidden ? "opacity-0" : "opacity-100"}`}
            style={{
              objectPosition: "center top",
              maskImage: BACKDROP_MASK_DESKTOP,
              WebkitMaskImage: BACKDROP_MASK_DESKTOP,
              maskComposite: "intersect",
              WebkitMaskComposite: "source-in",
            }}
          />
        </>
      ) : (
        <div className="absolute inset-0 bg-gradient-to-b from-bg-elevated to-transparent" />
      )}
      {trailer}
      {/* Sombra a la izquierda (escritorio) para leer el texto sobre
          fondos claros. */}
      <div
        className="pointer-events-none absolute inset-0 hidden bg-gradient-to-r from-black/60 via-black/25 to-transparent md:block"
        style={{ maskImage: SCRIM_MASK, WebkitMaskImage: SCRIM_MASK }}
      />
    </div>

    <div className="relative z-10 px-6 pb-6 pt-[calc(min(56.25vw,460px)_-_2.5rem)] sm:px-10 md:flex md:min-h-[560px] md:items-end md:gap-10 md:pb-12 md:pt-[calc(var(--topbar-height)_+_2.5rem)] lg:px-16">
      {posterUrl && (
        <img
          src={posterUrl}
          alt={posterAlt}
          className="hidden w-[200px] shrink-0 rounded-(--radius-lg) object-cover shadow-2xl shadow-black/60 md:block lg:w-[240px]"
        />
      )}
      <div className="flex w-full max-w-2xl flex-col gap-4">
        <div className="flex flex-col items-center gap-2 text-center md:items-start md:text-left">{title}</div>
        <div className="flex flex-col items-center gap-2 md:items-start">{facts}</div>
        <div className="flex items-center gap-3 pt-1">{actions}</div>
        {pickers}
        <div className="flex flex-col gap-3">{body}</div>
      </div>
    </div>
  </section>
);

const PLAY_ICON = (
  <svg className="size-5 shrink-0" viewBox="0 0 24 24" fill="currentColor" aria-hidden>
    <path d="M8 5v14l11-7z" />
  </svg>
);

/** Reproducir: cristal teñido del color de acento; a lo ancho en móvil. */
export const HeroPlayButton: FC<{
  onClick: () => void;
  label: ReactNode;
  disabled?: boolean;
  /** Progreso de lo ya visto (0-100), como línea al pie del botón. */
  progress?: number | null;
}> = ({ onClick, label, disabled = false, progress = null }) => (
  <button
    type="button"
    onClick={onClick}
    disabled={disabled}
    data-glass-host=""
    className="relative inline-flex h-12 flex-1 items-center justify-center gap-2 overflow-hidden rounded-full bg-accent px-7 text-[15px] font-semibold text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white/70 disabled:cursor-not-allowed disabled:opacity-50 md:h-11 md:flex-none"
  >
    <HubGlass material="tinted" />
    {PLAY_ICON}
    <span>{label}</span>
    {progress != null && progress > 0 && (
      <span
        aria-hidden
        className="absolute bottom-0 left-0 h-0.5 bg-white/70"
        style={{ width: `${Math.min(100, Math.max(0, progress))}%` }}
      />
    )}
  </button>
);

/** Favorito: botón redondo de cristal oscuro. */
export const HeroFavoriteButton: FC<{ isFavorite: boolean; onToggle: () => void }> = ({ isFavorite, onToggle }) => {
  const { t } = useTranslation();
  return (
    <button
      type="button"
      onClick={onToggle}
      data-glass-host=""
      className="relative flex size-12 shrink-0 cursor-pointer items-center justify-center rounded-full border border-white/20 bg-black/40 md:size-11"
      aria-label={isFavorite ? t("itemDetail.removeFromFavorites") : t("itemDetail.addToFavorites")}
    >
      <HubGlass tint={0.55} />
      <svg
        className={`size-5 transition-colors ${isFavorite ? "fill-error text-error" : "text-white"}`}
        viewBox="0 0 24 24"
        fill={isFavorite ? "currentColor" : "none"}
        stroke="currentColor"
        strokeWidth={2}
        aria-hidden
      >
        <path
          strokeLinecap="round"
          strokeLinejoin="round"
          d="M20.84 4.61a5.5 5.5 0 00-7.78 0L12 5.67l-1.06-1.06a5.5 5.5 0 00-7.78 7.78l1.06 1.06L12 21.23l7.78-7.78 1.06-1.06a5.5 5.5 0 000-7.78z"
        />
      </svg>
    </button>
  );
};
