// Ajustes → "Inicio": ordenar y encender o apagar las filas. Cada cambio se
// guarda al instante. Flechas y no arrastrar: son pocas filas, y las flechas
// van con el teclado y con el dedo sin nada más.

import { useTranslation } from "react-i18next";
import {
  ChevronDown,
  ChevronUp,
  CirclePlay,
  Clapperboard,
  Clock,
  Flame,
  Globe,
  MonitorPlay,
  Radio,
  Sparkles,
  Users,
  type LucideIcon,
} from "lucide-react";
import { useLibraries } from "@/api/hooks";
import { useAllPeerLibraries } from "@/api/hooks/federation";
import { useHomeRegion } from "@/api/hooks/online";
import type { OnlineHome, OnlineList } from "@/api/types";
import { Button, Spinner } from "@/components/common";
import { GlassPanel } from "@/components/common/GlassPanel";
import { GlassSelect } from "@/components/common/GlassSelect";
import { GlassSwitch } from "@/components/common/GlassToggle";
import { useListTitle } from "@/components/online/onlineList";
import { addonLists, listKey, platformLists, tmdbList, type HomeRow, type HomeRowId } from "./homeRows";
import { useHomeRows } from "./useHomeRows";

const ROWS: Record<HomeRowId, { icon: LucideIcon; title: string; hint: string }> = {
  continue: { icon: CirclePlay, title: "home.continueWatching", hint: "settings.homeLayout.hintContinue" },
  live: { icon: Radio, title: "home.liveNow", hint: "settings.homeLayout.hintLive" },
  recent: { icon: Clock, title: "home.recent", hint: "settings.homeLayout.hintRecent" },
  recommended: { icon: Sparkles, title: "home.recommendedForYou", hint: "settings.homeLayout.hintRecommended" },
  trending: { icon: Flame, title: "home.rowTrending", hint: "settings.homeLayout.hintTrending" },
  cinema: { icon: Clapperboard, title: "home.rowCinema", hint: "settings.homeLayout.hintCinema" },
  platforms: { icon: MonitorPlay, title: "home.rowPlatforms", hint: "settings.homeLayout.hintPlatforms" },
  friends: { icon: Users, title: "home.peerRecent", hint: "settings.homeLayout.hintFriends" },
};

export function HomeLayoutSettings() {
  const { t } = useTranslation();
  const { rows, online, save, reset } = useHomeRows();
  const empty = useEmptyRows(online);

  if (!rows) {
    return (
      <div className="flex justify-center py-8">
        <Spinner />
      </div>
    );
  }

  const lists = new Map(addonLists(online).map((l) => [`list:${listKey(l)}`, l]));
  const toggle = (id: HomeRow["id"]) => save(rows.map((r) => (r.id === id ? { ...r, visible: !r.visible } : r)));
  const move = (from: number, to: number) => {
    const next = [...rows];
    [next[from], next[to]] = [next[to], next[from]];
    save(next);
  };

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-text-muted">{t("settings.homeLayout.intro")}</p>
      {online?.region && <RegionPicker serverRegion={online.region} />}

      <GlassPanel flat>
        <ol className="divide-y divide-white/10" aria-label={t("settings.homeLayout.listLabel")}>
          {rows.map((row, i) => {
            const controls = {
              visible: row.visible,
              onToggle: () => toggle(row.id),
              onUp: i > 0 ? () => move(i, i - 1) : undefined,
              onDown: i < rows.length - 1 ? () => move(i, i + 1) : undefined,
            };
            const list = lists.get(row.id);
            if (list) return <AddonListItem key={row.id} list={list} {...controls} />;
            // La lista de un add-on, mientras no se sabe cuáles hay.
            if (!(row.id in ROWS)) return null;
            const id = row.id as HomeRowId;
            return (
              <RowItem
                key={id}
                icon={ROWS[id].icon}
                title={t(ROWS[id].title)}
                hint={empty.has(id) ? t("settings.homeLayout.empty") : t(ROWS[id].hint)}
                disabled={empty.has(id)}
                {...controls}
              />
            );
          })}
        </ol>
      </GlassPanel>

      <div className="flex justify-end">
        <Button variant="secondary" size="sm" onClick={reset}>
          {t("settings.homeLayout.reset")}
        </Button>
      </div>
    </div>
  );
}

/** Las filas que no pueden tener nada: sin canales, sin amigos, sin TMDb. */
function useEmptyRows(online: OnlineHome | undefined): Set<HomeRowId> {
  const { data: libraries } = useLibraries();
  const { data: peers } = useAllPeerLibraries();
  const empty = new Set<HomeRowId>();
  if (libraries && !libraries.some((l) => l.content_type === "livetv")) empty.add("live");
  if (peers?.length === 0) empty.add("friends");
  if (online) {
    if (!tmdbList(online, "trending") && !online.rails.some((r) => r.items.length > 0)) empty.add("trending");
    if (!tmdbList(online, "now_playing")) empty.add("cinema");
    if (platformLists(online).length === 0) empty.add("platforms");
  }
  return empty;
}

interface RowItemProps {
  icon: LucideIcon;
  title: string;
  hint: string;
  visible: boolean;
  disabled?: boolean;
  onToggle: () => void;
  onUp?: () => void;
  onDown?: () => void;
}

function AddonListItem({ list, ...controls }: { list: OnlineList } & Omit<RowItemProps, "icon" | "title" | "hint">) {
  const title = useListTitle(list);
  return <RowItem icon={Globe} title={title} hint={list.addon_name} {...controls} />;
}

function RowItem({ icon: Icon, title, hint, visible, disabled = false, onToggle, onUp, onDown }: RowItemProps) {
  const { t } = useTranslation();
  const on = visible && !disabled;
  const arrow =
    "rounded p-1 text-text-secondary transition-colors hover:bg-white/10 hover:text-text-primary disabled:opacity-30 disabled:hover:bg-transparent";
  return (
    <li className="flex items-center gap-3 px-4 py-3">
      <div className="flex flex-col">
        <button type="button" onClick={onUp} disabled={!onUp} aria-label={`${t("settings.homeLayout.moveUp")}: ${title}`} className={arrow}>
          <ChevronUp className="size-4" aria-hidden />
        </button>
        <button type="button" onClick={onDown} disabled={!onDown} aria-label={`${t("settings.homeLayout.moveDown")}: ${title}`} className={arrow}>
          <ChevronDown className="size-4" aria-hidden />
        </button>
      </div>
      <Icon className={`size-[18px] shrink-0 ${on ? "text-accent-light" : "text-text-muted"}`} aria-hidden />
      <div className="min-w-0 flex-1">
        <p className={`text-sm font-medium ${on ? "text-text-primary" : "text-text-muted"}`}>{title}</p>
        <p className="text-xs text-text-muted">{hint}</p>
      </div>
      <GlassSwitch checked={on} onChange={onToggle} disabled={disabled} aria-label={title} />
    </li>
  );
}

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

function RegionPicker({ serverRegion }: { serverRegion: string }) {
  const { t, i18n } = useTranslation();
  const [region, setRegion] = useHomeRegion();
  const names = regionNames(i18n.language);
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="min-w-0">
        <p className="text-sm font-medium text-text-primary">{t("settings.homeLayout.regionTitle")}</p>
        <p className="text-xs text-text-muted">{t("settings.homeLayout.regionHint")}</p>
      </div>
      <GlassSelect
        value={region}
        onChange={setRegion}
        label={t("settings.homeLayout.regionTitle")}
        options={[
          {
            value: "",
            label: t("settings.homeLayout.regionAuto", { country: names?.of(serverRegion) ?? serverRegion }),
          },
          ...REGIONS.map((r) => ({ value: r, label: names?.of(r) ?? r })),
        ]}
      />
    </div>
  );
}
