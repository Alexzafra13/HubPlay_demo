// HomeLayoutSettings — the Settings → "Inicio" panel.
//
// Lists every section the user's home page can render (continue
// watching, next up, trending, live now, plus one "Latest in X" per
// library) and lets the viewer:
//
//   - Toggle each section on/off
//   - Move sections up / down with arrow buttons
//   - Reset to the server-generated default
//
// Why arrow buttons instead of drag-and-drop: zero new dependencies,
// accessible by keyboard out of the box, works on touch without
// extra hit-target tuning, and the typical home has 5-8 sections —
// fast enough to reorder without DnD.
//
// Persistence model: every change calls usePutHomeLayout immediately
// and optimistically updates the React Query cache, so the home
// page mirrors the change on next mount without waiting for the
// roundtrip. Failures revert the optimistic patch via the
// mutation's onError.

import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { Trans } from "react-i18next";
import {
  useHomeLayout,
  usePutHomeLayout,
} from "@/api/hooks";
import { useHomeRegion, useOnlineHome, useOnlineListRail } from "@/api/hooks/online";
import type { HomeLayout, HomeSection, OnlineList } from "@/api/types";
import { Button, Spinner } from "@/components/common";
import { GlassSelect } from "@/components/common/GlassSelect";
import { GlassSwitch } from "@/components/common/GlassToggle";
import { GlassPanel } from "@/components/common/GlassPanel";
import { useListTitle, useRailTitle } from "@/components/online/onlineList";
import { listKey, mergeHomeSections } from "./homeSections";

// Países para las filas de TMDb (plataformas y cartelera de cada uno).
const REGIONS = ["ES", "MX", "AR", "CO", "CL", "PE", "US", "GB", "FR", "DE", "IT", "PT", "BR"];

// Los nombres de los países en el idioma de la app; sin Intl.DisplayNames,
// el código a secas.
function regionNames(lang: string): Intl.DisplayNames | null {
  try {
    return new Intl.DisplayNames([lang || "es"], { type: "region" });
  } catch {
    return null;
  }
}

export function HomeLayoutSettings() {
  const { t, i18n } = useTranslation();
  const { data: stored, isLoading } = useHomeLayout();
  const putLayout = usePutHomeLayout();
  const online = useOnlineHome();
  const [region, setRegion] = useHomeRegion();
  // Todas las filas que puede tener Inicio: las guardadas y las online
  // que hay ahora (add-ons, TMDb), como las pinta Inicio.
  const layout = useMemo(
    () => (stored ? { ...stored, sections: mergeHomeSections(stored.sections, online.data) } : undefined),
    [stored, online.data],
  );
  const lists = useMemo(() => new Map((online.data?.lists ?? []).map((l) => [listKey(l), l])), [online.data]);
  const names = regionNames(i18n.language);
  const serverRegion = online.data?.region ?? "";
  const regionOptions = [
    {
      value: "",
      label: serverRegion
        ? t("settings.homeLayout.regionAuto", {
            country: names?.of(serverRegion) ?? serverRegion,
            defaultValue: `Automático (${serverRegion})`,
          })
        : t("settings.homeLayout.regionAutoPlain", { defaultValue: "Automático" }),
    },
    ...REGIONS.map((r) => ({ value: r, label: names?.of(r) ?? r })),
  ];

  const apply = (next: HomeLayout) => {
    putLayout.mutate(next);
  };

  const toggleVisible = (id: string) => {
    if (!layout) return;
    apply({
      ...layout,
      sections: layout.sections.map((s) =>
        s.id === id ? { ...s, visible: !s.visible } : s,
      ),
    });
  };

  const move = (idx: number, delta: -1 | 1) => {
    if (!layout) return;
    const newIdx = idx + delta;
    if (newIdx < 0 || newIdx >= layout.sections.length) return;
    const next = [...layout.sections];
    [next[idx], next[newIdx]] = [next[newIdx], next[idx]];
    apply({ ...layout, sections: next });
  };

  const resetDefaults = () => {
    if (!layout) return;
    // Sending an empty section list signals "blow away my custom
    // layout" — the GET endpoint then re-derives the default from
    // the user's libraries on the next read. The frontend
    // immediately invalidates the layout query so the new defaults
    // come back without a manual refresh.
    apply({ version: 1, sections: [] });
  };

  if (isLoading) {
    return (
      <div className="flex justify-center py-8">
        <Spinner />
      </div>
    );
  }

  if (!layout) return null;

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-text-muted">
        <Trans
          i18nKey="settings.homeLayout.intro"
          defaults="Reordena y activa/desactiva las secciones que aparecen en tu página de Inicio. Los cambios se guardan al instante y se aplican solo a tu cuenta."
        />
      </p>

      {online.data?.region !== "" && online.data?.region !== undefined && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <p className="text-sm font-medium text-text-primary">
              {t("settings.homeLayout.regionTitle", { defaultValue: "País de las plataformas" })}
            </p>
            <p className="text-xs text-text-muted">
              {t("settings.homeLayout.regionHint", {
                defaultValue: "Las filas de Netflix, Prime Video, cines… salen con lo que hay en este país.",
              })}
            </p>
          </div>
          <GlassSelect
            value={region}
            onChange={setRegion}
            label={t("settings.homeLayout.regionTitle", { defaultValue: "País de las plataformas" })}
            options={regionOptions}
          />
        </div>
      )}

      <GlassPanel flat>
        <ol
          className="divide-y divide-white/10"
          aria-label={t("settings.homeLayout.listLabel", {
            defaultValue: "Secciones del inicio",
          })}
        >
          {layout.sections.map((section, idx) => (
            <SectionRow
              key={section.id}
              section={section}
              list={section.type === "online_list" ? lists.get(section.key ?? "") : undefined}
              index={idx}
              total={layout.sections.length}
              onMoveUp={() => move(idx, -1)}
              onMoveDown={() => move(idx, +1)}
              onToggle={() => toggleVisible(section.id)}
              disabled={putLayout.isPending}
            />
          ))}
        </ol>
      </GlassPanel>

      <div className="flex items-center justify-between">
        <p className="text-xs text-text-muted">
          {putLayout.isPending
            ? t("settings.homeLayout.saving", { defaultValue: "Guardando..." })
            : putLayout.isError
              ? t("settings.homeLayout.saveFailed", {
                  defaultValue: "No se pudo guardar — reintenta el cambio.",
                })
              : t("settings.homeLayout.savedHint", {
                  defaultValue: "Los cambios se guardan automáticamente.",
                })}
        </p>
        <Button variant="secondary" size="sm" onClick={resetDefaults} disabled={putLayout.isPending}>
          {t("settings.homeLayout.reset", {
            defaultValue: "Restaurar valores por defecto",
          })}
        </Button>
      </div>
    </div>
  );
}

interface SectionRowProps {
  section: HomeSection;
  /** online_list: la lista de /home. */
  list?: OnlineList;
  index: number;
  total: number;
  onMoveUp: () => void;
  onMoveDown: () => void;
  onToggle: () => void;
  disabled: boolean;
}

function SectionRow({
  section,
  list,
  index,
  total,
  onMoveUp,
  onMoveDown,
  onToggle,
  disabled,
}: SectionRowProps) {
  const { t } = useTranslation();
  const railTitle = useRailTitle(section.key ?? "");
  const listTitle = useListTitle(list ?? { name: "", type: "movie" });
  // Una lista vacía (plataforma sin nada en el país, add-on sin títulos)
  // no se puede encender: en Inicio no saldría.
  const firstPage = useOnlineListRail(list ?? { addon: "", type: "", id: "" }, !!list);
  const empty = !!section.unavailable || (!!list && firstPage.data?.items.length === 0);
  const label =
    section.type === "online_rail" ? railTitle : section.type === "online_list" ? listTitle : sectionLabel(t, section);
  const kind =
    section.type === "online_rail"
      ? t("settings.homeLayout.kindOnline", { defaultValue: "Online" })
      : section.type === "online_list"
        ? (list?.addon_name ?? "")
        : sectionKind(t, section.type);
  const on = section.visible && !empty;
  const isFirst = index === 0;
  const isLast = index === total - 1;

  return (
    <li className="flex items-center gap-3 px-4 py-3">
      <div className="flex flex-col">
        <button
          type="button"
          onClick={onMoveUp}
          disabled={disabled || isFirst}
          aria-label={t("settings.homeLayout.moveUp", {
            defaultValue: "Mover arriba",
          })}
          className="rounded p-1 text-text-secondary hover:text-text-primary hover:bg-bg-elevated disabled:opacity-30 disabled:hover:bg-transparent transition-colors"
        >
          <svg width="14" height="14" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <path d="M5 12l5-5 5 5" />
          </svg>
        </button>
        <button
          type="button"
          onClick={onMoveDown}
          disabled={disabled || isLast}
          aria-label={t("settings.homeLayout.moveDown", {
            defaultValue: "Mover abajo",
          })}
          className="rounded p-1 text-text-secondary hover:text-text-primary hover:bg-bg-elevated disabled:opacity-30 disabled:hover:bg-transparent transition-colors"
        >
          <svg width="14" height="14" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
            <path d="M5 8l5 5 5-5" />
          </svg>
        </button>
      </div>

      <SectionIcon type={section.type} />

      <div className="flex-1 min-w-0">
        <p className={`text-sm font-medium truncate ${on ? "text-text-primary" : "text-text-muted"}`}>
          {label}
        </p>
        <p className="text-xs text-text-muted">
          {empty ? t("settings.homeLayout.empty", { defaultValue: "Sin contenido" }) : kind}
        </p>
      </div>

      <GlassSwitch checked={on} onChange={onToggle} disabled={disabled || empty} aria-label={label} />
    </li>
  );
}

function SectionIcon({ type }: { type: HomeSection["type"] }) {
  const cls = "size-4 text-accent-light";
  switch (type) {
    case "continue_watching":
      return (
        <svg className={cls} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
          <circle cx="10" cy="10" r="7.5" />
          <path d="M8 7l5 3-5 3z" fill="currentColor" />
        </svg>
      );
    case "next_up":
      return (
        <svg className={cls} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
          <path d="M5 5l5 5-5 5" />
          <path d="M11 5l5 5-5 5" />
        </svg>
      );
    case "trending":
      return (
        <svg className={cls} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
          <path d="M3 14l4-4 3 3 7-7" />
          <path d="M13 6h4v4" />
        </svg>
      );
    case "live_now":
      return (
        <svg className={cls} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
          <circle cx="10" cy="10" r="3" fill="currentColor" />
          <path d="M5 5a7 7 0 000 10M15 5a7 7 0 010 10" />
        </svg>
      );
    case "latest_in_library":
      return (
        <svg className={cls} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
          <rect x="3" y="3" width="14" height="14" rx="1.5" />
          <path d="M3 8h14M8 3v14" />
        </svg>
      );
    case "online_rail":
    case "online_list":
      // Online: un globo, como la etiqueta de las tarjetas online.
      return (
        <svg className={cls} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
          <circle cx="10" cy="10" r="7.5" />
          <path d="M2.5 10h15M10 2.5c2 2.2 3 4.7 3 7.5s-1 5.3-3 7.5c-2-2.2-3-4.7-3-7.5s1-5.3 3-7.5z" />
        </svg>
      );
    default:
      // Recomendaciones, colecciones, canales y amigos: una estrella.
      return (
        <svg className={cls} viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
          <path d="M10 3l2.1 4.3 4.7.7-3.4 3.3.8 4.7L10 13.8 5.8 16l.8-4.7L3.2 8l4.7-.7z" />
        </svg>
      );
  }
}

function sectionTypeLabel(t: ReturnType<typeof useTranslation>["t"], type: HomeSection["type"]): string {
  switch (type) {
    case "continue_watching":
      return t("home.continueWatching");
    case "next_up":
      return t("home.nextUp");
    case "trending":
      return t("home.trending", { defaultValue: "Tendencia esta semana" });
    case "live_now":
      return t("home.liveNow", { defaultValue: "En directo ahora" });
    case "latest_in_library":
      return t("settings.homeLayout.libraryRail", {
        defaultValue: "Rail por biblioteca",
      });
    case "because_you_watched":
      return t("home.becauseYouWatchedLoading", { defaultValue: "Porque viste…" });
    case "recommended":
      return t("home.recommendedForYou", { defaultValue: "Recomendados para ti" });
    case "collections":
      return t("collections.title", { defaultValue: "Colecciones" });
    case "favorite_channels":
      return t("home.favoriteChannels", { defaultValue: "Canales favoritos" });
    case "peer_continue_watching":
      return t("home.peerContinueWatching", { defaultValue: "Sigue viendo en tus pares" });
    case "peer_recent":
      return t("home.peerRecent", { defaultValue: "Recientes en tus pares" });
    case "online_rail":
    case "online_list":
      return t("settings.homeLayout.kindOnline", { defaultValue: "Online" });
  }
}

// De dónde sale la fila, bajo su nombre (antes se repetía el nombre).
function sectionKind(t: ReturnType<typeof useTranslation>["t"], type: HomeSection["type"]): string {
  switch (type) {
    case "live_now":
    case "favorite_channels":
      return t("settings.homeLayout.kindLiveTV", { defaultValue: "TV en directo" });
    case "peer_continue_watching":
    case "peer_recent":
      return t("settings.homeLayout.kindPeers", { defaultValue: "Servidores amigos" });
    case "online_rail":
    case "online_list":
      return t("settings.homeLayout.kindOnline", { defaultValue: "Online" });
    default:
      return t("settings.homeLayout.kindLibrary", { defaultValue: "Tu biblioteca" });
  }
}

function sectionLabel(t: ReturnType<typeof useTranslation>["t"], section: HomeSection): string {
  if (section.type === "latest_in_library") {
    const name = section.library_name ?? "?";
    return t("home.latestIn", { library: name, defaultValue: `Reciente en ${name}` });
  }
  return sectionTypeLabel(t, section.type);
}

