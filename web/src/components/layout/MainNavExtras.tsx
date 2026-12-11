import { NavLink } from "react-router";
import { useTranslation } from "react-i18next";
import { Tv as TvIcon, Users as UsersIcon } from "lucide-react";
import { useAuthStore } from "@/store/auth";
import { useAllPeerLibraries } from "@/api/hooks/federation";
import {
  useLibraries,
  useCollections,
  useGenres,
  useLatestItems,
} from "@/api/hooks/media";
import { useChannelFavorites } from "@/api/hooks/channels";
import type { NavGroup } from "./navConfig";

// Cuerpo del desplegable de Películas / Series / TV en vivo. Arriba las
// vistas (con icono) y los géneros o categorías como píldoras; abajo una
// fila visual: colecciones o lo último añadido (pósters) y los canales
// favoritos (logos). Todo sale del catálogo real: nada de listas fijas.

// Píldoras de géneros: los más usados, para que quepan en dos o tres filas.
const GENRE_LIMIT = 12;
// Pósters o logos de la fila de abajo.
const STRIP_LIMIT = 6;

type Close = () => void;

export function MegaMenuBody({
  sectionId,
  groups,
  onItemClick,
}: {
  sectionId: string;
  groups: NavGroup[];
  onItemClick: Close;
}) {
  const [views, categories] = groups;
  const base = sectionId === "series" ? "/series" : "/movies";
  return (
    <div className="flex flex-col gap-5">
      <div className="grid grid-cols-[200px_minmax(0,1fr)] gap-6">
        {views && <ViewList group={views} onItemClick={onItemClick} />}
        {sectionId === "live-tv" ? (
          categories && (
            <PillSection labelKey={categories.labelKey}>
              {categories.links.map((l) => (
                <Pill
                  key={l.to}
                  to={l.to}
                  onClick={onItemClick}
                  labelKey={l.labelKey}
                />
              ))}
            </PillSection>
          )
        ) : (
          <GenrePills
            type={sectionId === "series" ? "series" : "movie"}
            base={base}
            onItemClick={onItemClick}
          />
        )}
      </div>
      {sectionId === "movies" && <MoviesStrip onItemClick={onItemClick} />}
      {sectionId === "series" && (
        <LatestStrip type="series" base={base} onItemClick={onItemClick} />
      )}
      {sectionId === "live-tv" && <FavoritesStrip onItemClick={onItemClick} />}
      {sectionId !== "live-tv" && (
        <LibraryChips
          contentType={sectionId === "series" ? "shows" : "movies"}
          base={base}
          onItemClick={onItemClick}
        />
      )}
    </div>
  );
}

// ─── Piezas ─────────────────────────────────────────────────────────

function Heading({ children }: { children: React.ReactNode }) {
  return (
    <p className="mb-2 px-2.5 text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
      {children}
    </p>
  );
}

function ViewList({
  group,
  onItemClick,
}: {
  group: NavGroup;
  onItemClick: Close;
}) {
  const { t } = useTranslation();
  return (
    <div>
      <Heading>{t(group.labelKey)}</Heading>
      <ul className="flex flex-col gap-0.5">
        {group.links.map((link) => {
          const Icon = link.icon;
          return (
            <li key={link.to}>
              <NavLink
                to={link.to}
                end
                onClick={onItemClick}
                role="menuitem"
                className="flex items-center gap-3 rounded-xl px-2.5 py-2 text-[13.5px] text-white/85 transition-colors hover:bg-white/10 hover:text-white"
              >
                {Icon && (
                  <span className="grid size-7 shrink-0 place-items-center rounded-lg bg-white/[0.08]">
                    <Icon className="size-3.5" strokeWidth={1.8} />
                  </span>
                )}
                <span className="truncate">{t(link.labelKey)}</span>
              </NavLink>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

function PillSection({
  labelKey,
  children,
}: {
  labelKey: string;
  children: React.ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <div className="min-w-0">
      <Heading>{t(labelKey)}</Heading>
      <div className="flex flex-wrap gap-1.5 px-1">{children}</div>
    </div>
  );
}

function Pill({
  to,
  onClick,
  labelKey,
  label,
  count,
}: {
  to: string;
  onClick: Close;
  labelKey?: string;
  label?: string;
  count?: number;
}) {
  const { t } = useTranslation();
  return (
    <NavLink
      to={to}
      onClick={onClick}
      role="menuitem"
      className="inline-flex items-center gap-1.5 rounded-full bg-white/[0.07] px-3 py-1.5 text-[13px] text-white/85 transition-colors hover:bg-white/15 hover:text-white"
    >
      {labelKey ? t(labelKey) : label}
      {count !== undefined && (
        <span className="text-[11px] tabular-nums text-white/40">{count}</span>
      )}
    </NavLink>
  );
}

function GenrePills({
  type,
  base,
  onItemClick,
}: {
  type: "movie" | "series";
  base: string;
  onItemClick: Close;
}) {
  const { data } = useGenres(type);
  const top = [...(data ?? [])]
    .sort((a, b) => b.count - a.count)
    .slice(0, GENRE_LIMIT);
  if (top.length === 0) return null;
  return (
    <PillSection labelKey="navMenu.genres">
      {top.map((g) => (
        <Pill
          key={g.name}
          to={`${base}?genre=${encodeURIComponent(g.name)}`}
          onClick={onItemClick}
          label={g.name}
          count={g.count}
        />
      ))}
    </PillSection>
  );
}

function StripHeader({
  labelKey,
  to,
  onClick,
}: {
  labelKey: string;
  to: string;
  onClick: Close;
}) {
  const { t } = useTranslation();
  return (
    <div className="mb-2 flex items-baseline justify-between px-2.5">
      <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
        {t(labelKey)}
      </p>
      <NavLink
        to={to}
        onClick={onClick}
        role="menuitem"
        className="text-[12px] font-medium text-accent hover:text-accent-light"
      >
        {t("navMenu.seeAll.more")} →
      </NavLink>
    </div>
  );
}

function PosterTile({
  to,
  onClick,
  url,
  title,
}: {
  to: string;
  onClick: Close;
  url?: string | null;
  title: string;
}) {
  return (
    <NavLink
      to={to}
      onClick={onClick}
      role="menuitem"
      className="group min-w-0"
    >
      {url ? (
        <img
          src={url}
          alt=""
          loading="lazy"
          className="aspect-[2/3] w-full rounded-lg bg-white/5 object-cover ring-1 ring-white/10 transition-transform duration-200 group-hover:scale-[1.03]"
        />
      ) : (
        <span className="block aspect-[2/3] w-full rounded-lg bg-white/[0.06] ring-1 ring-white/10" />
      )}
      <span className="mt-1.5 block truncate px-0.5 text-[12px] text-white/70 group-hover:text-white">
        {title}
      </span>
    </NavLink>
  );
}

function Strip({ children }: { children: React.ReactNode }) {
  return <div className="border-t border-white/10 pt-4">{children}</div>;
}

// Películas: las colecciones (sagas) si hay; si no, lo último añadido.
function MoviesStrip({ onItemClick }: { onItemClick: Close }) {
  const { data } = useCollections({ staleTime: 5 * 60_000 });
  const collections = (data?.collections ?? []).slice(0, STRIP_LIMIT);
  if (collections.length === 0) {
    return (
      <LatestStrip type="movie" base="/movies" onItemClick={onItemClick} />
    );
  }
  return (
    <Strip>
      <StripHeader
        labelKey="navMenu.collections"
        to="/collections"
        onClick={onItemClick}
      />
      <div className="grid grid-cols-6 gap-3 px-1">
        {collections.map((c) => (
          <PosterTile
            key={c.id}
            to={`/collections/${encodeURIComponent(c.id)}`}
            onClick={onItemClick}
            url={c.poster_url}
            title={c.name}
          />
        ))}
      </div>
    </Strip>
  );
}

function LatestStrip({
  type,
  base,
  onItemClick,
}: {
  type: "movie" | "series";
  base: string;
  onItemClick: Close;
}) {
  const { data } = useLatestItems(undefined, { type, staleTime: 60_000 });
  const items = (data ?? []).slice(0, STRIP_LIMIT);
  if (items.length === 0) return null;
  return (
    <Strip>
      <StripHeader
        labelKey="navMenu.recent"
        to={`${base}?sort=added`}
        onClick={onItemClick}
      />
      <div className="grid grid-cols-6 gap-3 px-1">
        {items.map((it) => (
          <PosterTile
            key={it.id}
            to={`${base}/${encodeURIComponent(it.id)}`}
            onClick={onItemClick}
            url={it.poster_url}
            title={it.title}
          />
        ))}
      </div>
    </Strip>
  );
}

// Sin favoritos no sale: arriba ya está el enlace "Favoritos".
function FavoritesStrip({ onItemClick }: { onItemClick: Close }) {
  const { data } = useChannelFavorites({ staleTime: 60_000 });
  const top = (data ?? []).slice(0, STRIP_LIMIT);
  if (top.length === 0) return null;
  return (
    <Strip>
      <StripHeader
        labelKey="navMenu.favorites"
        to="/live-tv?tab=explorar&fav=1"
        onClick={onItemClick}
      />
      <div className="grid grid-cols-6 gap-3 px-1">
        {top.map((ch) => (
          <NavLink
            key={ch.id}
            to={`/live-tv?channel=${encodeURIComponent(ch.id)}`}
            onClick={onItemClick}
            role="menuitem"
            className="group min-w-0"
          >
            <span className="grid aspect-video w-full place-items-center rounded-lg bg-white/[0.07] p-2 ring-1 ring-white/10 transition-colors group-hover:bg-white/15">
              {ch.logo_url ? (
                <img
                  src={ch.logo_url}
                  alt=""
                  loading="lazy"
                  className="max-h-full max-w-full object-contain"
                />
              ) : (
                <TvIcon className="size-5 text-white/50" strokeWidth={1.6} />
              )}
            </span>
            <span className="mt-1.5 block truncate px-0.5 text-[12px] text-white/70 group-hover:text-white">
              {ch.name}
            </span>
          </NavLink>
        ))}
      </div>
    </Strip>
  );
}

// Bibliotecas (solo si hay más de una: con una, "Todas" ya es ella) y
// las compartidas por servidores amigos (admin).
function LibraryChips({
  contentType,
  base,
  onItemClick,
}: {
  contentType: "movies" | "shows";
  base: string;
  onItemClick: Close;
}) {
  const { t } = useTranslation();
  const isAdmin = useAuthStore((s) => s.user?.role === "admin");
  const { data: libraries } = useLibraries({ staleTime: 60_000 });
  const { data: peerLibs } = useAllPeerLibraries();
  const own = (libraries ?? []).filter((l) => l.content_type === contentType);
  const shared = isAdmin
    ? (peerLibs ?? []).filter((l) => l.content_type === contentType)
    : [];
  if (own.length < 2 && shared.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1.5 border-t border-white/10 px-1 pt-4">
      <span className="mr-1 px-1.5 text-[11px] font-semibold uppercase tracking-[0.12em] text-white/45">
        {t("navMenu.libraries")}
      </span>
      {own.length >= 2 &&
        own.map((lib) => (
          <Pill
            key={lib.id}
            to={`${base}?library_id=${encodeURIComponent(lib.id)}`}
            onClick={onItemClick}
            label={lib.name}
          />
        ))}
      {shared.map((lib) => (
        <NavLink
          key={`${lib.peer_id}:${lib.library_id}`}
          to={`/peers/${lib.peer_id}/libraries/${lib.library_id}`}
          onClick={onItemClick}
          role="menuitem"
          className="inline-flex items-center gap-1.5 rounded-full bg-white/[0.07] px-3 py-1.5 text-[13px] text-white/85 transition-colors hover:bg-white/15 hover:text-white"
        >
          <UsersIcon className="size-3.5 text-white/50" strokeWidth={1.7} />
          {lib.library_name} · {lib.peer_name}
        </NavLink>
      ))}
    </div>
  );
}
