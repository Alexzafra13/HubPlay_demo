import { useEffect, useRef, useState } from "react";
import { useOnlineHome, useOnlineListRail } from "@/api/hooks";
import type { OnlineList } from "@/api/types";
import { Skeleton } from "@/components/common";
import { HomeRail } from "@/components/home/HomeRail";
import { OnlineCard } from "./OnlineCard";
import { onlineListHref, useListTitle, useRailTitle } from "./onlineList";
import { listKey } from "@/components/home/homeSections";
import { POSTER_ITEM } from "@/components/home/railSizes";

function SkeletonCards() {
  return Array.from({ length: 7 }, (_, i) => (
    <div key={i} className={POSTER_ITEM}>
      <Skeleton variant="rectangular" className="aspect-[2/3] w-full rounded-lg" />
    </div>
  ));
}

// Las filas online de Inicio, cada una en el sitio que le da el ajuste
// ("Personalizar inicio"): las de los catálogos (Tendencias, Nuevos, Lo
// más visto) y las listas de los add-ons y de TMDb.

/** Una fila de /home (trending | new | top). Sin títulos no pinta nada. */
export function OnlineRailSection({ id }: { id: string }) {
  const { data } = useOnlineHome();
  const title = useRailTitle(id);
  const rail = data?.rails.find((r) => r.id === id);
  if (!rail || rail.items.length === 0) return null;
  return (
    <HomeRail title={title}>
      {rail.items.map((it) => (
        <div key={it.id} className={POSTER_ITEM}>
          <OnlineCard title={it} />
        </div>
      ))}
    </HomeRail>
  );
}

/** Una lista de /home por su clave (addon/tipo/id). */
export function OnlineListSection({ listKey: key }: { listKey: string }) {
  const { data } = useOnlineHome();
  const list = data?.lists.find((l) => listKey(l) === key);
  return list ? <ListRail list={list} /> : null;
}

// Una lista de un add-on: se pide al acercarse a la pantalla, así diez
// listas no son diez peticiones al abrir Inicio.
function ListRail({ list }: { list: OnlineList }) {
  const ref = useRef<HTMLDivElement>(null);
  const [near, setNear] = useState(false);
  const title = useListTitle(list);
  const { data } = useOnlineListRail(list, near);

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
  }, [near]);

  // Sin nada con fuente, la fila sobra.
  if (data && data.items.length === 0) return null;
  return (
    <div ref={ref}>
      <HomeRail title={title} linkTo={onlineListHref(list)}>
        {data ? (
          data.items.map((it) => (
            <div key={it.id} className={POSTER_ITEM}>
              <OnlineCard title={it} />
            </div>
          ))
        ) : (
          <SkeletonCards />
        )}
      </HomeRail>
    </div>
  );
}
