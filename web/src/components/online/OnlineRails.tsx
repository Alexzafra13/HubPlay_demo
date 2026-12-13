import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useOnlineHome, useOnlineListRail } from "@/api/hooks";
import type { OnlineList, OnlineRailID } from "@/api/types";
import { Skeleton } from "@/components/common";
import { HomeRail } from "@/components/home/HomeRail";
import { OnlineCard } from "./OnlineCard";
import { onlineListHref, useListTitle } from "./onlineList";

const CARD = "w-[140px] shrink-0 sm:w-[160px] md:w-[180px] lg:w-[200px]";

function SkeletonCards() {
  return Array.from({ length: 7 }, (_, i) => (
    <div key={i} className={CARD}>
      <Skeleton variant="rectangular" className="aspect-[2/3] w-full rounded-lg" />
    </div>
  ));
}

// Tendencias / Nuevos / Lo más visto y, debajo, una fila por cada lista
// de los add-ons (GET /home). Sin add-ons de catálogos no pinta nada.
export function OnlineRails() {
  const { t } = useTranslation();
  const { data, isLoading, isError } = useOnlineHome();

  const titles: Record<OnlineRailID, string> = {
    trending: t("online.railTrending", { defaultValue: "Tendencias" }),
    new: t("online.railNew", { defaultValue: "Nuevos" }),
    top: t("online.railTop", { defaultValue: "Lo más visto" }),
  };

  if (isError) return null;
  if (isLoading) {
    return (
      <HomeRail title={titles.trending}>
        <SkeletonCards />
      </HomeRail>
    );
  }
  return (
    <>
      {(data?.rails ?? []).map((rail) => (
        <HomeRail key={rail.id} title={titles[rail.id]}>
          {rail.items.map((it) => (
            <div key={it.id} className={CARD}>
              <OnlineCard title={it} />
            </div>
          ))}
        </HomeRail>
      ))}
      {(data?.lists ?? []).map((l) => (
        <ListRail key={`${l.addon}/${l.type}/${l.id}`} list={l} />
      ))}
    </>
  );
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
            <div key={it.id} className={CARD}>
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
