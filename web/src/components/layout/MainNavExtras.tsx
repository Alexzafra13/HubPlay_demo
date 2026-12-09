import { NavLink } from "react-router";
import { useTranslation } from "react-i18next";
import { Tv as TvIcon, Users as UsersIcon } from "lucide-react";
import { useAuthStore } from "@/store/auth";
import { useAllPeerLibraries } from "@/api/hooks/federation";
import { useLibraries, useCollections } from "@/api/hooks/media";
import { useChannelFavorites } from "@/api/hooks/channels";
import type {
  FederationUnifiedLibrary,
  Library,
  CollectionListEntry,
  Channel,
} from "@/api/types";

// Filas por columna en los desplegables.
const EXTRA_LIST_LIMIT = 6;

export function SectionExtra({
  sectionId,
  onItemClick,
}: {
  sectionId: string;
  onItemClick: () => void;
}) {
  if (sectionId === "movies") return <MoviesExtra onItemClick={onItemClick} />;
  if (sectionId === "series") return <SeriesExtra onItemClick={onItemClick} />;
  if (sectionId === "live-tv") return <LiveTvExtra onItemClick={onItemClick} />;
  return null;
}

function ExtraColumn({ children }: { children: React.ReactNode }) {
  // No fixed min-width — the grid track (panel 720 - p-5 - gaps,
  // divided by 3 ≈ 205px) sets the column width. A static min-w would
  // overflow when bigger than the track and clip the row's hover
  // background corners against the panel's overflow-hidden.
  return <div className="min-w-0 flex flex-col gap-3">{children}</div>;
}

function ExtraSubheader({ labelKey }: { labelKey: string }) {
  const { t } = useTranslation();
  return (
    <p className="px-2 mb-1 text-[10px] font-semibold uppercase tracking-[0.14em] text-text-muted">
      {t(labelKey)}
    </p>
  );
}

function ExtraRow({
  to,
  onClick,
  leading,
  label,
  trailing,
}: {
  to: string;
  onClick: () => void;
  leading?: React.ReactNode;
  label: string;
  trailing?: React.ReactNode;
}) {
  return (
    <NavLink
      to={to}
      onClick={onClick}
      role="menuitem"
      className="flex items-center gap-2.5 px-2 py-1.5 rounded-md text-[13px] text-text-secondary hover:text-text-primary hover:bg-bg-hover transition-colors min-w-0"
    >
      {leading}
      <span className="truncate flex-1">{label}</span>
      {trailing}
    </NavLink>
  );
}

function ExtraEmpty({ labelKey }: { labelKey: string }) {
  const { t } = useTranslation();
  return (
    <p className="px-2 py-1 text-[12px] text-text-muted italic">
      {t(labelKey)}
    </p>
  );
}

function ExtraSeeAll({
  to,
  labelKey,
  onClick,
}: {
  to: string;
  labelKey: string;
  onClick: () => void;
}) {
  const { t } = useTranslation();
  return (
    <NavLink
      to={to}
      onClick={onClick}
      role="menuitem"
      className="mt-0.5 flex items-center justify-between px-2 py-1.5 rounded-md text-[12px] font-medium text-accent hover:bg-bg-hover transition-colors"
    >
      <span>{t(labelKey)}</span>
      <span aria-hidden>→</span>
    </NavLink>
  );
}

// ─── Movies extra: libraries + collections + peers ──────────────────

function MoviesExtra({ onItemClick }: { onItemClick: () => void }) {
  const { user } = useAuthStore();
  const isAdmin = user?.role === "admin";

  const { data: libraries } = useLibraries({ staleTime: 60_000 });
  const { data: collectionsData } = useCollections({ staleTime: 5 * 60_000 });
  const { data: peerLibs } = useAllPeerLibraries();

  const movieLibs = (libraries ?? []).filter(
    (l: Library) => l.content_type === "movies",
  );
  const collections = (collectionsData?.collections ?? []).slice(
    0,
    EXTRA_LIST_LIMIT,
  );
  const moviePeerLibs = isAdmin
    ? (peerLibs ?? []).filter(
        (l: FederationUnifiedLibrary) => l.content_type === "movies",
      )
    : [];

  const nothing =
    movieLibs.length === 0 &&
    collections.length === 0 &&
    moviePeerLibs.length === 0;

  return (
    <ExtraColumn>
      {movieLibs.length > 0 && (
        <div>
          <ExtraSubheader labelKey="navMenu.libraries" />
          <ul className="flex flex-col">
            {movieLibs.slice(0, EXTRA_LIST_LIMIT).map((lib) => (
              <li key={lib.id}>
                <ExtraRow
                  to={`/movies?library_id=${encodeURIComponent(lib.id)}`}
                  onClick={onItemClick}
                  label={lib.name}
                />
              </li>
            ))}
          </ul>
        </div>
      )}

      {collections.length > 0 && (
        <div>
          <ExtraSubheader labelKey="navMenu.collections" />
          <ul className="flex flex-col">
            {collections.map((c: CollectionListEntry) => (
              <li key={c.id}>
                <ExtraRow
                  to={`/collections/${encodeURIComponent(c.id)}`}
                  onClick={onItemClick}
                  leading={<CollectionPoster url={c.poster_url} alt={c.name} />}
                  label={c.name}
                />
              </li>
            ))}
          </ul>
          <ExtraSeeAll
            to="/collections"
            labelKey="navMenu.seeAll.collections"
            onClick={onItemClick}
          />
        </div>
      )}

      {moviePeerLibs.length > 0 && (
        <div>
          <ExtraSubheader labelKey="navMenu.shared" />
          <ul className="flex flex-col">
            {moviePeerLibs.slice(0, EXTRA_LIST_LIMIT).map((lib) => (
              <li key={`${lib.peer_id}:${lib.library_id}`}>
                <ExtraRow
                  to={`/peers/${lib.peer_id}/libraries/${lib.library_id}`}
                  onClick={onItemClick}
                  leading={
                    <UsersIcon
                      className="size-3.5 text-text-muted flex-shrink-0"
                      strokeWidth={1.7}
                    />
                  }
                  label={`${lib.library_name} · ${lib.peer_name}`}
                />
              </li>
            ))}
          </ul>
        </div>
      )}

      {nothing && <ExtraEmpty labelKey="navMenu.empty.movies" />}
    </ExtraColumn>
  );
}

// ─── Series extra: libraries + peers ────────────────────────────────

function SeriesExtra({ onItemClick }: { onItemClick: () => void }) {
  const { user } = useAuthStore();
  const isAdmin = user?.role === "admin";

  const { data: libraries } = useLibraries({ staleTime: 60_000 });
  const { data: peerLibs } = useAllPeerLibraries();

  const seriesLibs = (libraries ?? []).filter(
    (l: Library) => l.content_type === "shows",
  );
  const seriesPeerLibs = isAdmin
    ? (peerLibs ?? []).filter(
        (l: FederationUnifiedLibrary) => l.content_type === "shows",
      )
    : [];

  const nothing = seriesLibs.length === 0 && seriesPeerLibs.length === 0;

  return (
    <ExtraColumn>
      {seriesLibs.length > 0 && (
        <div>
          <ExtraSubheader labelKey="navMenu.libraries" />
          <ul className="flex flex-col">
            {seriesLibs.slice(0, EXTRA_LIST_LIMIT).map((lib) => (
              <li key={lib.id}>
                <ExtraRow
                  to={`/series?library_id=${encodeURIComponent(lib.id)}`}
                  onClick={onItemClick}
                  label={lib.name}
                />
              </li>
            ))}
          </ul>
        </div>
      )}

      {seriesPeerLibs.length > 0 && (
        <div>
          <ExtraSubheader labelKey="navMenu.shared" />
          <ul className="flex flex-col">
            {seriesPeerLibs.slice(0, EXTRA_LIST_LIMIT).map((lib) => (
              <li key={`${lib.peer_id}:${lib.library_id}`}>
                <ExtraRow
                  to={`/peers/${lib.peer_id}/libraries/${lib.library_id}`}
                  onClick={onItemClick}
                  leading={
                    <UsersIcon
                      className="size-3.5 text-text-muted flex-shrink-0"
                      strokeWidth={1.7}
                    />
                  }
                  label={`${lib.library_name} · ${lib.peer_name}`}
                />
              </li>
            ))}
          </ul>
        </div>
      )}

      {nothing && <ExtraEmpty labelKey="navMenu.empty.series" />}
    </ExtraColumn>
  );
}

// ─── LiveTV extra: favorite channels (click → open the player) ──────

function LiveTvExtra({ onItemClick }: { onItemClick: () => void }) {
  const { data: favorites } = useChannelFavorites({ staleTime: 60_000 });
  const top = (favorites ?? []).slice(0, EXTRA_LIST_LIMIT);

  return (
    <ExtraColumn>
      <div>
        <ExtraSubheader labelKey="navMenu.favorites" />
        {top.length > 0 ? (
          <>
            <ul className="flex flex-col">
              {top.map((ch: Channel) => (
                <li key={ch.id}>
                  <ExtraRow
                    to={`/live-tv?channel=${encodeURIComponent(ch.id)}`}
                    onClick={onItemClick}
                    leading={<ChannelLogo url={ch.logo_url} alt={ch.name} />}
                    label={ch.name}
                  />
                </li>
              ))}
            </ul>
            <ExtraSeeAll
              to="/live-tv?tab=explorar&fav=1"
              labelKey="navMenu.seeAll.favorites"
              onClick={onItemClick}
            />
          </>
        ) : (
          <ExtraEmpty labelKey="navMenu.empty.favorites" />
        )}
      </div>
    </ExtraColumn>
  );
}

// ─── Visual leadings (mini-poster, channel logo) ────────────────────

function CollectionPoster({ url, alt }: { url?: string; alt: string }) {
  if (!url) {
    return (
      <span
        aria-hidden
        className="flex-shrink-0 h-9 w-6 rounded-sm bg-bg-hover/60 flex items-center justify-center text-[9px] text-text-muted"
      >
        ◇
      </span>
    );
  }
  return (
    <img
      src={url}
      alt={alt}
      loading="lazy"
      className="flex-shrink-0 h-9 w-6 rounded-sm object-cover"
    />
  );
}

function ChannelLogo({ url, alt }: { url: string | null; alt: string }) {
  if (!url) {
    return (
      <span
        aria-hidden
        className="flex-shrink-0 size-6 rounded bg-bg-hover/60 flex items-center justify-center"
      >
        <TvIcon className="size-3 text-text-muted" strokeWidth={1.7} />
      </span>
    );
  }
  return (
    <img
      src={url}
      alt={alt}
      loading="lazy"
      className="flex-shrink-0 size-6 rounded object-contain bg-bg-hover/40 p-0.5"
    />
  );
}
