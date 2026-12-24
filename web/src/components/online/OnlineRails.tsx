import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useOnlineHome, useOnlineListRail, useUserPreference } from "@/api/hooks";
import type { OnlineList, OnlineTitle } from "@/api/types";
import { GlassPills } from "@/components/common/GlassPills";
import { HomeRail } from "@/components/home/HomeRail";
import { addonLists, listKey, platformLists, tmdbList } from "@/components/home/homeRows";
import { PosterSkeletons } from "@/components/home/PosterRail";
import { POSTER_ITEM } from "@/components/home/railSizes";
import { OnlineCard } from "./OnlineCard";
import { onlineListHref, useListTitle } from "./onlineList";

// Las filas online de Inicio. Cada lista se pide al acercarse a la pantalla:
// abrir Inicio no las pide todas.

/** Lo que está de moda: la lista semanal de TMDb o, sin TMDb, la de los
 *  catálogos, que ya viene con /home. */
export function TrendingRow() {
  const { t } = useTranslation();
  const { data } = useOnlineHome();
  const list = tmdbList(data, "trending");
  if (list) return <ListRail title={t("home.rowTrending")} lists={[{ list, label: list.name }]} />;
  const rail = data?.rails.find((r) => r.items.length > 0);
  if (!rail) return null;
  return (
    <HomeRail title={t("home.rowTrending")}>
      <Titles items={rail.items} />
    </HomeRail>
  );
}

/** En cartelera y próximos estrenos. */
export function CinemaRow() {
  const { t } = useTranslation();
  const { data } = useOnlineHome();
  const lists = ["now_playing", "upcoming"]
    .map((id) => tmdbList(data, id))
    .filter((l) => l !== undefined)
    .map((list) => ({ list, label: list.name }));
  const [chosen, setChosen] = useState("");
  return <ListRail title={t("home.rowCinema")} lists={lists} chosen={chosen} onChoose={setChosen} />;
}

/** Lo popular en la plataforma elegida; se recuerda cuál. */
export function PlatformsRow() {
  const { t } = useTranslation();
  const { data } = useOnlineHome();
  const [chosen, setChosen] = useUserPreference<string>("home.platform", "");
  const lists = platformLists(data).map((list) => ({ list, label: list.platform ?? list.name }));
  return <ListRail title={t("home.rowPlatforms")} lists={lists} chosen={chosen} onChoose={setChosen} />;
}

/** Una lista de un add-on (Trakt…) por su clave. */
export function AddonListRow({ id }: { id: string }) {
  const { data } = useOnlineHome();
  const list = addonLists(data).find((l) => listKey(l) === id);
  const title = useListTitle(list ?? { name: "", type: "movie" });
  return list ? <ListRail title={title} lists={[{ list, label: title }]} /> : null;
}

interface ListRailProps {
  title: string;
  lists: { list: OnlineList; label: string }[];
  /** Id de la lista elegida; si no está entre ellas, la primera. */
  chosen?: string;
  onChoose?: (id: string) => void;
}

/** Una fila de una lista, o de varias con botones para elegir cuál. */
function ListRail({ title, lists, chosen, onChoose }: ListRailProps) {
  const { t } = useTranslation();
  const ref = useRef<HTMLDivElement>(null);
  const [near, setNear] = useState(false);
  const list = (lists.find((l) => l.list.id === chosen) ?? lists[0])?.list;
  const { data, isError } = useOnlineListRail(list ?? { addon: "", type: "", id: "" }, near && !!list);
  const some = !!list;

  useEffect(() => {
    const el = ref.current;
    if (!el || near) return;
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) setNear(true);
      },
      { rootMargin: "600px" },
    );
    io.observe(el);
    return () => io.disconnect();
  }, [near, some]);

  if (!list) return null;
  const pick = lists.length > 1 && onChoose;
  const empty = isError || data?.items.length === 0;
  // Sin nada que enseñar la fila sobra; con botones, puede haberlo en otro.
  if (empty && !pick) return null;
  return (
    <div ref={ref}>
      <HomeRail
        title={title}
        linkTo={onlineListHref(list)}
        controls={
          pick && (
            <GlassPills
              label={title}
              options={lists.map((l) => ({ value: l.list.id, label: l.label }))}
              value={list.id}
              onChange={pick}
            />
          )
        }
      >
        {empty ? (
          <p className="py-10 text-sm text-text-muted">{t("home.rowEmpty")}</p>
        ) : data ? (
          <Titles items={data.items} />
        ) : (
          <PosterSkeletons />
        )}
      </HomeRail>
    </div>
  );
}

function Titles({ items }: { items: OnlineTitle[] }) {
  return items.map((it) => (
    <div key={it.id} className={POSTER_ITEM}>
      <OnlineCard title={it} />
    </div>
  ));
}
