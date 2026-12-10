// HeroBanner — the curated discovery surface of the Home page.
//
// Continue Watching deliberately doesn't appear here: the user already
// has a dedicated rail for it directly below, so a "Resume" slot in
// the hero would just duplicate that experience. The hero's job is to
// expose things the user *isn't* already engaging with — three tiers
// of intent, dedupe across them, hide tiers that have nothing useful.
//
//   1. New        - movie or series added to the library this calendar
//                   year that the user has not started. Episodes never
//                   appear in this tier (a fresh episode buried in
//                   season 4 isn't a hero candidate).
//   2. Trending   - the "Trending this week" rail's top hits. Server-
//                   wide aggregate (all users on this HubPlay), with
//                   the user-access ACL applied. Useful in shared
//                   deployments; in solo deploys it doubles as "your
//                   recent-7-day plays" and still gives discovery
//                   value when the user has more in their library
//                   than they remember.
//   3. Recommended- genre-affinity picks: items the user hasn't
//                   started that share genres with what they
//                   actively watch. Carries a "Porque te gusta {{X}}"
//                   subtitle so the slide explains itself.
//
// Episode slides keep the 2-col layout (season poster on the left,
// season backdrop behind) because future tiers (Next-up etc.) will
// reuse it. Movies / series keep the single-column layout.
//
// Rotation pauses while the pointer is over the hero so the user can
// read the overview without slides advancing under them. The slide
// indicator shows the intent tag (Nuevo / Trending / Recomendado)
// rather than blind bullets so the user can tell what each slide
// will give them at a glance.

import { HubGlass } from "@/components/liquid-glass/HubGlass";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate } from "react-router";
import { useTranslation } from "react-i18next";
import type { MediaItem } from "@/api/types";
import {
  type HeroBannerProps,
  type HeroSlot,
  buildSlots,
  pickBackdrop,
  pickPoster,
  pickLogo,
  detailHrefFor,
  playHrefFor,
  tagLabel,
  episodeBadge,
  type MetaPart,
  buildMetaParts,
} from "./heroSlots";

const HERO_INTERVAL = 8000;

function MetaRow({ parts }: { parts: MetaPart[] }) {
  if (parts.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
      {parts.map((part, i) => (
        <span key={part.key} className="flex items-center gap-2">
          {i > 0 && (
            <span
              aria-hidden="true"
              className="size-1 rounded-full bg-white/30"
            />
          )}
          {part.node}
        </span>
      ))}
    </div>
  );
}

function ReasonLine({ text }: { text?: string }) {
  if (!text) return null;
  return <span className="text-sm font-medium text-white/70">{text}</span>;
}

function PlayCta({
  href,
  navigate,
  t,
}: {
  href: string;
  navigate: (to: string) => void;
  t: (k: string) => string;
}) {
  const label = t("common.play");
  return (
    <button
      type="button"
      onClick={() => navigate(href)}
      className="flex items-center gap-2 rounded-lg bg-white px-7 py-3 text-sm font-bold text-black transition-all hover:bg-white/90 hover:scale-105 active:scale-95"
    >
      <svg className="size-5" viewBox="0 0 24 24" fill="currentColor">
        <path d="M8 5v14l11-7z" />
      </svg>
      {label}
    </button>
  );
}

function TitleBlock({
  item,
  detailHref,
  smallTitle,
}: {
  item: MediaItem;
  detailHref: string;
  smallTitle?: string;
}) {
  const logo = pickLogo(item);
  const headline =
    item.type === "episode" ? (item.series_title ?? item.title) : item.title;
  return (
    <Link to={detailHref} className="block w-fit">
      {logo ? (
        <div className="flex flex-col gap-1">
          <img
            src={logo}
            alt={headline}
            className="max-h-16 sm:max-h-20 lg:max-h-28 max-w-[70%] w-auto object-contain object-left drop-shadow-[0_2px_20px_rgba(0,0,0,0.8)]"
          />
          {smallTitle && (
            <span className="text-base sm:text-lg font-semibold text-white/85 mt-1 drop-shadow-[0_1px_8px_rgba(0,0,0,0.8)]">
              {smallTitle}
            </span>
          )}
        </div>
      ) : (
        <div className="flex flex-col gap-1">
          <h1 className="text-4xl font-semibold tracking-tight text-white sm:text-5xl lg:text-6xl drop-shadow-[0_2px_20px_rgba(0,0,0,0.8)]">
            {headline}
          </h1>
          {smallTitle && (
            <span className="text-base sm:text-lg font-semibold text-white/85 mt-1">
              {smallTitle}
            </span>
          )}
        </div>
      )}
    </Link>
  );
}

function SlideContents({
  slot,
  navigate,
}: {
  slot: HeroSlot;
  navigate: (to: string) => void;
}) {
  const { t } = useTranslation();
  const { item, tag } = slot;
  const detailHref = detailHrefFor(item);
  const playHref = playHrefFor(item);
  const badge = episodeBadge(item, t);

  // Tag chip + episode coordinates live on the same row above the
  // headline so the user reads context (Reanudar · T1 · E3) before the
  // title — same hierarchy Plex uses on its hero spotlight.
  const tagChip = (
    <div className="flex flex-wrap items-center gap-2 text-xs font-semibold uppercase tracking-wider">
      {/* Gota de cristal teñida con el color de acento; texto quieto y
          entero (el de GlassBadge corría y se cortaba en móvil). */}
      <span
        data-glass-host=""
        className="relative inline-flex h-[26px] items-center rounded-full bg-accent px-3 text-[11px] text-white"
      >
        <HubGlass material="tinted" swell={false} />
        {tagLabel(tag, t)}
      </span>
      {badge && (
        <span className="rounded-full border border-white/25 px-3 py-1 text-white/80">
          {badge}
        </span>
      )}
    </div>
  );

  const isEpisode = item.type === "episode";
  const episodeSubtitle = isEpisode ? item.title : undefined;

  // Hide year next to the title when the episode subtitle is taking
  // that line; the year of the series is rarely useful for an episode
  // slide and adds visual noise.
  const metaParts = buildMetaParts(item, isEpisode);

  if (isEpisode) {
    const poster = pickPoster(item);
    return (
      <div className="absolute bottom-0 left-0 right-0 px-4 pb-10 md:px-12 md:pb-16">
        <div className="flex flex-col gap-6 md:flex-row md:items-end md:gap-8">
          {poster && (
            <div className="hidden md:block flex-shrink-0">
              <Link to={detailHref}>
                <img
                  src={poster}
                  alt=""
                  className="h-64 w-44 rounded-lg object-cover shadow-[0_10px_40px_rgba(0,0,0,0.6)] ring-1 ring-white/10 transition-transform hover:scale-[1.02]"
                />
              </Link>
            </div>
          )}
          <div className="flex max-w-2xl flex-col gap-5">
            {tagChip}
            <TitleBlock
              item={item}
              detailHref={detailHref}
              smallTitle={episodeSubtitle}
            />
            <ReasonLine text={slot.reason} />
            <MetaRow parts={metaParts} />
            {item.overview != null && (
              // En móvil la descripción larga ensucia el hero y se solapa
              // con el título del backdrop — se oculta y reaparece en sm+.
              <p className="hidden max-w-xl text-sm leading-relaxed text-white/60 sm:line-clamp-2">
                {item.overview}
              </p>
            )}
            <div className="flex items-center gap-3 pt-1">
              <PlayCta href={playHref} navigate={navigate} t={t} />
              <Link
                to={detailHref}
                className="text-sm font-medium text-white/60 transition-colors hover:text-white/90"
              >
                {t("home.viewDetails")}
                <span aria-hidden="true" className="ml-1.5">
                  ›
                </span>
              </Link>
            </div>
          </div>
        </div>
      </div>
    );
  }

  // Movie / series single-column layout. Looks like the original hero
  // but driven by the same primitives so styling stays consistent.
  return (
    <div className="absolute bottom-0 left-0 right-0 px-4 pb-10 md:px-12 md:pb-16">
      <div className="flex max-w-2xl flex-col gap-5">
        {tagChip}
        <TitleBlock item={item} detailHref={detailHref} />
        <ReasonLine text={slot.reason} />
        <MetaRow parts={metaParts} />
        {item.overview != null && (
          // En móvil la descripción larga ensucia el hero y se solapa
          // con el título del backdrop — se oculta y reaparece en sm+.
          <p className="hidden max-w-xl text-sm leading-relaxed text-white/60 sm:line-clamp-3">
            {item.overview}
          </p>
        )}
        <div className="flex items-center gap-3 pt-1">
          <PlayCta href={playHref} navigate={navigate} t={t} />
          <Link
            to={detailHref}
            className="text-sm font-medium text-white/60 transition-colors hover:text-white/90"
          >
            {t("home.viewDetails")}
            <span aria-hidden="true" className="ml-1.5">
              ›
            </span>
          </Link>
        </div>
      </div>
    </div>
  );
}

export function HeroBanner(props: HeroBannerProps) {
  const navigate = useNavigate();
  const { t } = useTranslation();
  const slots = useMemo(() => buildSlots(props), [props]);

  const [activeIndex, setActiveIndex] = useState(0);
  const [paused, setPaused] = useState(false);

  useEffect(() => {
    if (slots.length <= 1 || paused) return;
    const timer = setInterval(() => {
      setActiveIndex((prev) => (prev + 1) % slots.length);
    }, HERO_INTERVAL);
    return () => clearInterval(timer);
  }, [slots.length, paused]);

  const goTo = useCallback((idx: number) => setActiveIndex(idx), []);
  const goNext = useCallback(
    () => setActiveIndex((prev) => (prev + 1) % slots.length),
    [slots.length],
  );
  const goPrev = useCallback(
    () => setActiveIndex((prev) => (prev - 1 + slots.length) % slots.length),
    [slots.length],
  );

  // Swipe táctil en móvil: el carrusel sólo avanzaba solo o por los
  // bullets, así que con el dedo no respondía. Registramos el gesto
  // horizontal y, si supera el umbral, navegamos prev/next. Pausamos la
  // rotación automática mientras el dedo está en el hero (equivalente
  // táctil del onMouseEnter, que en touch nunca dispara) para que no
  // cambie de slide a media lectura.
  const touchStartX = useRef<number | null>(null);
  const onTouchStart = (e: React.TouchEvent) => {
    touchStartX.current = e.touches[0]?.clientX ?? null;
    setPaused(true);
  };
  const onTouchEnd = (e: React.TouchEvent) => {
    const start = touchStartX.current;
    touchStartX.current = null;
    setPaused(false);
    if (start == null || slots.length <= 1) return;
    const dx = (e.changedTouches[0]?.clientX ?? start) - start;
    if (Math.abs(dx) < 40) return; // tap o micro-arrastre: no es swipe
    if (dx < 0) goNext();
    else goPrev();
  };

  if (slots.length === 0) return null;
  // Clamp the active index in render rather than via a reset effect
  // so we never carry a stale index after the slot list shrinks
  // (avoids cascading setState-in-effect renders for an edge-case UI).
  const safeIndex = activeIndex < slots.length ? activeIndex : 0;
  const slot = slots[safeIndex];

  return (
    <section
      className="relative -mx-4 md:-mx-6 h-[70vh] min-h-[450px] max-h-[750px] overflow-hidden touch-pan-y"
      style={{ marginTop: "calc(var(--topbar-height) * -1)" }}
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onTouchStart={onTouchStart}
      onTouchEnd={onTouchEnd}
    >
      {slots.map((s, i) => {
        const bg = pickBackdrop(s.item);
        if (!bg) return null;
        // En móvil el hueco es vertical: el fondo 16:9 se recortaba al
        // tercio central (y con él el título dibujado). El póster 2:3 encaja.
        const poster = pickPoster(s.item);
        return (
          <picture key={s.key}>
            {poster && <source media="(max-width: 767px)" srcSet={poster} />}
            <img
              src={bg}
              alt=""
              // object-position lifts the framing so subjects' faces
              // (which sit in the upper third on most movie / series
              // backdrops) don't get cropped by the bottom gradient.
              // Pure `object-cover` defaults to centre-centre, which
              // routinely chops off the top of heads on portrait-heavy
              // posters (Transformers / superhero ensembles especially).
              // 50% 28% biases up enough to preserve heads without
              // exposing letterboxing on landscape-heavy backdrops.
              className={`absolute inset-0 size-full object-cover [object-position:50%_28%] transition-opacity duration-1000 ${
                i === safeIndex ? "opacity-100" : "opacity-0"
              }`}
            />
          </picture>
        );
      })}

      <div className="absolute inset-0 bg-gradient-to-t from-bg-base from-5% via-bg-base/60 via-30% to-transparent to-70%" />
      <div className="absolute inset-0 bg-gradient-to-r from-bg-base/80 via-bg-base/20 via-50% to-transparent" />

      <SlideContents slot={slot} navigate={navigate} />

      {slots.length > 1 && (
        <div className="absolute bottom-4 left-4 right-4 md:left-12 md:right-12 flex items-center justify-center gap-2">
          {slots.map((s, i) => (
            <button
              key={s.key}
              type="button"
              onClick={() => goTo(i)}
              aria-label={tagLabel(s.tag, t)}
              className={`h-1 rounded-full transition-all duration-300 ${
                i === safeIndex
                  ? "w-10 bg-white"
                  : "w-4 bg-white/30 hover:bg-white/50"
              }`}
            />
          ))}
        </div>
      )}
    </section>
  );
}
