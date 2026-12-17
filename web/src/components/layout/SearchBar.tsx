import { HubGlass } from "@/components/liquid-glass/HubGlass";
import { useEffect, useMemo, useRef, useState } from "react";
import { useLocation, useNavigate, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { m, AnimatePresence } from "framer-motion";
import {
  Search as SearchIcon,
  X,
  ArrowRight,
  Loader2,
  Clock,
} from "lucide-react";
import { useSearch, useHomeTrending } from "@/api/hooks";
import { usePeersSearch } from "@/api/hooks/federation";
import type { HomeTrendingItem } from "@/api/types";
import { useDebounce } from "@/hooks/useDebounce";
import { useIsMobile } from "@/hooks/useIsMobile";
import {
  addRecentSearch,
  clearRecentSearches,
  getRecentSearches,
  removeRecentSearch,
} from "@/components/search/recentSearches";
import {
  SearchResultsView,
  SearchNoResults,
} from "@/components/search/SearchResultsView";

// SearchBar — collapsed by default to a single magnifier icon. Click
// expands the icon into an inline input (spring animation). Typing
// drops a full-width panel from below the topbar with grouped
// results — same layout as the dedicated /search page so the user
// gets a consistent experience between the dropdown and the page.
//
// Behavior modes:
//   · /search, /live-tv  → "filter mode": value
//     mirrored to URL `?q=`, no dropdown (the page is the result
//     surface). On /live-tv the query filters channels + programmes
//     in place.
//   · everywhere else             → "search mode": local query,
//     full-width dropdown, Enter goes to /search?q=…

// En estas páginas el buscador filtra lo que se ve (y lo deja en `?q=`) en
// vez de abrir resultados. Películas y Series solo en su portada: en sus
// fichas (/movies/:id) busca en todo el catálogo.
const FILTER_ROUTES = ["/search", "/live-tv"];
const FILTER_EXACT = ["/movies", "/series"];

// Descubrir tiene su propio buscador grande: con el de arriba eran dos, y
// con ?q= el de arriba se abría solo y emborronaba la página.
const OWN_SEARCH_ROUTES = ["/archive"];

function isFilterRoute(pathname: string): boolean {
  return (
    FILTER_EXACT.includes(pathname) ||
    FILTER_ROUTES.some((p) => pathname === p || pathname.startsWith(p + "/"))
  );
}

export function SearchBar() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const [searchParams, setSearchParams] = useSearchParams();

  const filterMode = isFilterRoute(pathname);
  const urlQuery = searchParams.get("q") ?? "";
  const [open, setOpen] = useState(urlQuery.length > 0);

  const [localQuery, setLocalQuery] = useState("");
  // Al filtrar, texto propio y la URL detrás: la URL se actualiza con
  // retraso (transición del router) y, si la caja leyera de ella, al
  // escribir rápido se perdían letras. Se toma de la URL al cambiar de página.
  const [filterText, setFilterText] = useState(urlQuery);
  const [textPath, setTextPath] = useState(pathname);
  if (textPath !== pathname) {
    setTextPath(pathname);
    setFilterText(urlQuery);
  }
  const query = filterMode ? filterText : localQuery;

  const inputRef = useRef<HTMLInputElement>(null);
  const wrapRef = useRef<HTMLDivElement>(null);
  const isMobile = useIsMobile();

  const debounced = useDebounce(query.trim(), 220);
  const dropdownActive = open && !filterMode && debounced.length > 0;
  const suggestionsActive = open && !filterMode && query.length === 0;

  const { data, isFetching } = useSearch(debounced, {
    enabled: dropdownActive,
    staleTime: 30_000,
  });
  const results = useMemo(() => data ?? [], [data]);
  // Federated hits run alongside the local query while the dropdown
  // is open. The fetch is conditional on dropdownActive so we don't
  // fan out to every paired peer for an empty / closed bar. Late
  // peer hits join the panel under "From your peers" without
  // disturbing the local rail above them.
  const peers = usePeersSearch(debounced, dropdownActive);
  const peerHits = peers.data?.hits ?? [];
  const dropdownLoading = isFetching || peers.isFetching;
  const dropdownEmpty =
    !dropdownLoading && results.length === 0 && peerHits.length === 0;

  // Auto-expand if the URL already has ?q= when the page mounts
  // (filter route deep link, or user reloaded the tab mid-search).
  // Render-time guarded setState — derives `open` from URL state
  // instead of running an effect on every render.
  const urlKey = (filterMode ? "f:" : "") + urlQuery;
  const [lastUrlKey, setLastUrlKey] = useState(urlKey);
  if (lastUrlKey !== urlKey) {
    setLastUrlKey(urlKey);
    if (filterMode && urlQuery.length > 0 && !open) {
      setOpen(true);
    }
  }

  // ⌘K / Ctrl+K opens from anywhere.
  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        openSearch();
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // Outside-click closes the dropdown AND collapses the bar if empty.
  // The dropdown lives outside `wrapRef` (it's a full-width fixed
  // panel below the topbar), so we have to whitelist its container too
  // — handled by giving the dropdown its own ref and checking both.
  const dropdownRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    function onDoc(e: MouseEvent) {
      const target = e.target as Node;
      if (
        wrapRef.current?.contains(target) ||
        dropdownRef.current?.contains(target)
      ) {
        return;
      }
      // Closed-without-collapse if the bar is non-empty so the user
      // doesn't lose their query when dismissing the dropdown.
      if (query.length === 0) {
        setOpen(false);
      } else if (dropdownActive || suggestionsActive) {
        // Just close the panel; keep the bar wide and the value.
        // (We toggle `open` off then back on synchronously to drop
        // the panel without losing the input width — but actually
        // the panel hides naturally because dropdownActive depends
        // on `open`. To dismiss without unmounting the bar, leave
        // open=true but rely on a separate "panelClosed" flag.)
        // Simplest: keep open=true, but the panel re-opens on focus.
        // For now, just close everything; the user can click again.
        setOpen(false);
      }
    }
    document.addEventListener("mousedown", onDoc);
    return () => document.removeEventListener("mousedown", onDoc);
  }, [open, query, dropdownActive, suggestionsActive]);

  function openSearch() {
    setOpen(true);
    requestAnimationFrame(() => inputRef.current?.focus());
  }

  function closeAndClear() {
    if (filterMode) {
      setFilterText("");
      const next = new URLSearchParams(searchParams);
      next.delete("q");
      setSearchParams(next, { replace: true });
    } else {
      setLocalQuery("");
    }
    setOpen(false);
  }

  function setQuery(value: string) {
    if (filterMode) {
      setFilterText(value);
      const next = new URLSearchParams(searchParams);
      if (value) next.set("q", value);
      else next.delete("q");
      setSearchParams(next, { replace: true });
    } else {
      setLocalQuery(value);
    }
  }

  function handleSubmit(e?: React.FormEvent) {
    if (e) e.preventDefault();
    const trimmed = query.trim();
    if (!trimmed) return;
    if (!filterMode) {
      addRecentSearch(trimmed);
      navigate(`/search?q=${encodeURIComponent(trimmed)}`);
      setLocalQuery("");
      setOpen(false);
    }
  }

  // Page-aware placeholder.
  const placeholder = pathname.startsWith("/live-tv")
    ? t("liveTV.searchPlaceholder", { defaultValue: "Busca canales o programas…" })
    : pathname === "/movies"
      ? searchParams.get("view") === "collections"
        ? t("collections.searchPlaceholder")
        : t("movies.searchPlaceholder")
      : pathname === "/series"
        ? t("series.searchPlaceholder")
        : t("topbar.searchPlaceholder");

  const panelOpen = dropdownActive || suggestionsActive;

  const inputProps = {
    ref: inputRef,
    value: query,
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => setQuery(e.target.value),
    onKeyDown: (e: React.KeyboardEvent<HTMLInputElement>) => {
      if (e.key === "Escape") {
        e.preventDefault();
        if (query) setQuery("");
        else setOpen(false);
      }
    },
    placeholder,
    autoComplete: "off",
    spellCheck: false,
    enterKeyHint: "search" as const,
  };

  if (OWN_SEARCH_ROUTES.includes(pathname)) return null;

  return (
    <>
      {/* Móvil abierto: la búsqueda ocupa toda la barra de arriba, con
          "Cancelar", como en iOS. El campo de 320 px que crecía hacia la
          izquierda tapaba el logo a medias. Letra de 16 px: con menos,
          Safari hace zoom al enfocar. */}
      {isMobile && open && (
        <div
          ref={wrapRef}
          className="fixed inset-x-0 top-0 z-50 flex items-center gap-3 bg-bg-base px-4"
          style={{ height: "var(--topbar-height)" }}
        >
          <form
            onSubmit={handleSubmit}
            role="search"
            className="flex h-10 min-w-0 flex-1 items-center gap-2 rounded-full bg-white/[0.08] pr-1.5 pl-3.5"
          >
            <SearchIcon className="size-[18px] shrink-0 text-text-muted" strokeWidth={1.8} aria-hidden />
            <input
              {...inputProps}
              // Enfoque al montar, dentro del toque: si no, iOS no saca el teclado.
              autoFocus
              aria-label={t("nav.search")}
              className="min-w-0 flex-1 border-none bg-transparent p-0 text-[16px] text-text-primary outline-none placeholder:text-text-muted/80"
            />
            {dropdownLoading && dropdownActive && (
              <Loader2 className="size-4 shrink-0 animate-spin text-text-muted" strokeWidth={1.8} />
            )}
            {query.length > 0 && (
              <button
                type="button"
                onClick={() => {
                  setQuery("");
                  inputRef.current?.focus();
                }}
                className="flex size-7 shrink-0 items-center justify-center rounded-full text-text-muted"
                aria-label={t("search.clear", { defaultValue: "Borrar" })}
              >
                <X className="size-4" strokeWidth={2} />
              </button>
            )}
          </form>
          <button type="button" onClick={closeAndClear} className="shrink-0 text-[15px] font-medium text-text-primary">
            {t("common.cancel")}
          </button>
        </div>
      )}

      {/* Reserved 36×36 slot in the topbar flex flow — the expanded
          search panel is absolute right-0 inside it, so growing left
          to 320px never displaces the centered MainNav (the previous
          layout pushed siblings every time the bar opened).
          Estilo expandido: pill (rounded-full) con ring sutil en
          reposo y glow del color accent cuando el input tiene foco,
          para que enseñar el campo no sea una caja gris cualquiera. */}
      <div ref={isMobile && open ? undefined : wrapRef} className="relative size-9 flex-shrink-0">
        <m.div
          data-glass-host=""
          layout
          initial={false}
          animate={{ width: open ? 320 : 36 }}
          transition={{ type: "spring", stiffness: 380, damping: 32, mass: 0.6 }}
          className={[
            "group absolute right-0 top-0 h-9 flex items-center rounded-full overflow-hidden transition-[background-color,box-shadow] duration-200",
            open
              ? "bg-bg-overlay/95 backdrop-blur-xl ring-1 ring-white/10 shadow-[0_6px_20px_-6px_rgba(0,0,0,0.55)]"
              : "bg-bg-hover/40 ring-1 ring-white/8 hover:ring-white/20",
          ].join(" ")}
        >
          <HubGlass tint={open ? 0.6 : 0.3} blur={open ? 6 : 1.5} />
          <button
            type="button"
            onClick={() => (open ? inputRef.current?.focus() : openSearch())}
            className="flex items-center justify-center size-9 flex-shrink-0 text-text-secondary hover:text-text-primary transition-colors"
            aria-label={t("nav.search")}
            aria-expanded={open}
          >
            <SearchIcon className="size-[17px]" strokeWidth={1.8} />
          </button>

          {open && !isMobile && (
            <form onSubmit={handleSubmit} className="flex-1 flex items-center pr-1.5">
              <input
                {...inputProps}
                className="flex-1 min-w-0 bg-transparent border-none outline-none text-[13px] text-text-primary placeholder:text-text-muted/80 p-0"
              />
              {dropdownLoading && dropdownActive && (
                <Loader2 className="size-3.5 mx-1.5 text-text-muted animate-spin flex-shrink-0" strokeWidth={1.8} />
              )}
              {query.length > 0 ? (
                <button
                  type="button"
                  onClick={() => setQuery("")}
                  className="flex items-center justify-center size-6 rounded-full text-text-muted hover:text-text-primary hover:bg-white/8 transition-colors flex-shrink-0"
                  aria-label={t("common.cancel")}
                >
                  <X className="size-3.5" strokeWidth={2} />
                </button>
              ) : (
                <button
                  type="button"
                  onClick={closeAndClear}
                  className="flex items-center justify-center flex-shrink-0"
                  aria-label={t("nav.closeMenu")}
                >
                  <kbd className="px-1.5 py-0.5 rounded-md text-[10px] font-medium text-text-muted bg-white/5 ring-1 ring-white/10 hover:text-text-primary hover:ring-white/25 transition-colors">
                    Esc
                  </kbd>
                </button>
              )}
            </form>
          )}
        </m.div>
      </div>

      {/* Full-width drop-down panel anchored to the bottom of the
          topbar. Lives outside the bar's relative parent so it can
          stretch the entire viewport width — Plex-style drawer. */}
      <AnimatePresence>
        {panelOpen && (
          <>
            {/* Backdrop — subtle dim of the page underneath, just
                enough to focus the eye on the panel without making
                the rest of the UI look offline. Starts below the
                topbar so the bar stays clickable. */}
            <m.div
              initial={{ opacity: 0 }}
              animate={{ opacity: 1 }}
              exit={{ opacity: 0 }}
              transition={{ duration: 0.14 }}
              className="fixed inset-0 z-40 bg-black/35 backdrop-blur-[3px]"
              style={{ top: "var(--topbar-height)" }}
              aria-hidden
            />

            <m.div
              ref={dropdownRef}
              initial={{ opacity: 0, y: -8 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0, y: -8 }}
              transition={{ duration: 0.18, ease: [0.32, 0.72, 0, 1] }}
              // Móvil: superficie sólida a pantalla completa (bottom-0) —
              // antes el panel era translúcido y sólo cubría el contenido,
              // así que el hero asomaba por detrás y el texto se solapaba.
              // Desktop: dropdown que crece con el contenido.
              className="fixed inset-x-0 bottom-0 z-50 bg-bg-base md:bottom-auto md:border-b md:border-border md:bg-bg-overlay md:shadow-2xl md:shadow-black/60"
              style={{ top: "var(--topbar-height)" }}
              role="region"
              aria-label={t("nav.search")}
            >
              <div className="mx-auto h-full max-w-[1400px] overflow-y-auto p-4 md:h-auto md:max-h-[calc(100dvh-var(--topbar-height)-24px)] md:p-6">
                {dropdownActive ? (
                  dropdownEmpty ? (
                    <SearchNoResults query={debounced} />
                  ) : (
                    <>
                      <SearchResultsView
                        items={results}
                        peerHits={peerHits}
                        perSectionLimit={6}
                        onItemClick={() => {
                          addRecentSearch(debounced);
                          setLocalQuery("");
                          setOpen(false);
                        }}
                        onPeerHitClick={() => {
                          setLocalQuery("");
                          setOpen(false);
                        }}
                      />
                      <button
                        type="button"
                        onClick={() => handleSubmit()}
                        className="mt-6 w-full flex items-center justify-center gap-2 h-11 rounded-lg border border-border-subtle text-[13px] text-text-secondary hover:text-text-primary hover:bg-bg-hover transition-colors"
                      >
                        <span>
                          {t("topbar.viewAllResults", {
                            defaultValue: "Ver todos los resultados",
                          })}
                        </span>
                        <kbd className="px-1.5 py-0.5 rounded text-[10px] font-medium bg-bg-base/60 border border-border-subtle">
                          Enter
                        </kbd>
                        <ArrowRight className="size-3.5" strokeWidth={1.7} />
                      </button>
                    </>
                  )
                ) : (
                  <SuggestionsPanel
                    onSearch={(q) => {
                      setQuery(q);
                      inputRef.current?.focus();
                    }}
                    onPick={(href) => {
                      navigate(href);
                      setOpen(false);
                    }}
                  />
                )}
              </div>
            </m.div>
          </>
        )}
      </AnimatePresence>
    </>
  );
}

// ─── Antes de escribir ──────────────────────────────────────────────────────
//
// Como Netflix o Apple TV: tus búsquedas recientes y lo más visto, en filas
// compactas. Antes eran tres carruseles de pósters (Continúa viendo,
// Tendencias, Recomendados) que repetían Inicio.

function SuggestionsPanel({
  onSearch,
  onPick,
}: {
  onSearch: (q: string) => void;
  onPick: (href: string) => void;
}) {
  const { t } = useTranslation();
  const [recent, setRecent] = useState(getRecentSearches);
  const { data: trending } = useHomeTrending({ staleTime: 60_000 });
  const top = (trending ?? []).slice(0, 6);

  return (
    <div className="mx-auto flex max-w-2xl flex-col gap-7">
      {recent.length > 0 && (
        <section>
          <div className="mb-1 flex items-baseline justify-between">
            <h2 className="text-[15px] font-semibold text-text-primary">
              {t("search.recent", { defaultValue: "Búsquedas recientes" })}
            </h2>
            <button
              type="button"
              onClick={() => setRecent(clearRecentSearches())}
              className="text-[13px] text-accent"
            >
              {t("search.clearRecent", { defaultValue: "Borrar" })}
            </button>
          </div>
          <ul>
            {recent.map((q) => (
              <li key={q} className="flex items-center border-b border-white/[0.06]">
                <button
                  type="button"
                  onClick={() => onSearch(q)}
                  className="flex min-w-0 flex-1 items-center gap-3 py-3 text-left text-[15px] text-text-secondary hover:text-text-primary"
                >
                  <Clock className="size-4 shrink-0 text-text-muted" strokeWidth={1.8} aria-hidden />
                  <span className="truncate">{q}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setRecent(removeRecentSearch(q))}
                  className="flex size-9 shrink-0 items-center justify-center text-text-muted hover:text-text-primary"
                  aria-label={`${t("search.removeRecent", { defaultValue: "Quitar" })}: ${q}`}
                >
                  <X className="size-4" strokeWidth={1.8} />
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      {top.length > 0 && (
        <section>
          <h2 className="mb-2 text-[15px] font-semibold text-text-primary">
            {t("search.topWatched", { defaultValue: "Lo más visto" })}
          </h2>
          <ul className="flex flex-col gap-1">
            {top.map((it) => (
              <li key={it.id}>
                <TopRow item={it} onPick={onPick} />
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

function TopRow({ item, onPick }: { item: HomeTrendingItem; onPick: (href: string) => void }) {
  const { t } = useTranslation();
  const isSeries = item.type === "series";
  const href = isSeries ? `/series/${item.id}` : `/movies/${item.id}`;
  const meta = [
    isSeries ? t("search.series", { defaultValue: "Serie" }) : t("search.movie", { defaultValue: "Película" }),
    item.year,
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <button
      type="button"
      onClick={() => onPick(href)}
      className="flex w-full items-center gap-3 rounded-lg p-1.5 text-left outline-none hover:bg-white/[0.05] focus-visible:ring-2 focus-visible:ring-accent"
    >
      <span
        className="relative aspect-[2/3] w-11 shrink-0 overflow-hidden rounded-md bg-bg-elevated"
        style={item.poster_color ? { background: item.poster_color } : undefined}
      >
        {item.poster_url && (
          <img src={item.poster_url} alt="" loading="lazy" decoding="async" className="absolute inset-0 size-full object-cover" />
        )}
      </span>
      <span className="flex min-w-0 flex-col">
        <span className="truncate text-[15px] font-medium text-text-primary">{item.title}</span>
        <span className="text-[12.5px] text-text-muted">{meta}</span>
      </span>
    </button>
  );
}
