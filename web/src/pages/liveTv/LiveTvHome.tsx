import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { useIsMobile } from "@/hooks/useIsMobile";
import type { Channel, EPGProgram } from "@/api/types";
import { EPGGrid, getNowPlaying, type CategoryFilter } from "@/components/livetv";
import { CategorySelect } from "@/components/livetv/CategorySelect";
import { GuidePreview } from "@/components/livetv/GuidePreview";
import { NowList } from "@/components/livetv/NowList";
import { useGuideFocus } from "@/components/livetv/guideFocus";
import { BrowseViewSwitch } from "@/components/media/BrowseViewSwitch";

type PhoneView = "now" | "guide";
const PHONE_VIEW_KEY = "hubplay.liveTv.phoneView";

function readPhoneView(): PhoneView {
  try {
    return localStorage.getItem(PHONE_VIEW_KEY) === "guide" ? "guide" : "now";
  } catch {
    return "now";
  }
}

/**
 * Inicio de la TV en vivo: ¿qué echan ahora? En PC, ficha del programa y
 * parrilla; en móvil y tablet, lista de canales o parrilla (se recuerda).
 */
export function LiveTvHome({
  channels,
  scheduleByChannel,
  activeChannel,
  playingChannel,
  category,
  counts,
  onCategoryChange,
  favoriteSet,
  onToggleFavorite,
  onPlay,
  onProgramDetail,
  header,
}: {
  channels: Channel[];
  scheduleByChannel: Record<string, EPGProgram[]>;
  /** El que suena o, si no hay, la primera fila visible con el filtro puesto. */
  activeChannel: Channel | null;
  playingChannel: Channel | null;
  category: CategoryFilter;
  counts: Record<CategoryFilter, number>;
  onCategoryChange: (next: CategoryFilter) => void;
  favoriteSet: Set<string>;
  onToggleFavorite: (channelId: string) => void;
  onPlay: (ch: Channel) => void;
  onProgramDetail: (ch: Channel, p: EPGProgram) => void;
  header: ReactNode;
}) {
  const { t } = useTranslation();
  // En PC, clic en un programa lo fija en la ficha (y su canal en el vídeo);
  // otro clic en el mismo, si está en directo, lo abre a pantalla completa.
  // En móvil no hay ficha: sale la hoja de detalle.
  const wideGuide = !useIsMobile(1024);
  const pinGuide = useGuideFocus((s) => s.pin);
  const [phoneView, setPhoneViewState] = useState<PhoneView>(readPhoneView);

  const setPhoneView = (v: PhoneView) => {
    setPhoneViewState(v);
    try {
      localStorage.setItem(PHONE_VIEW_KEY, v);
    } catch {
      // Sin almacenamiento (modo privado): vale solo para esta visita.
    }
  };

  return (
    <div className="flex flex-col gap-4">
      {wideGuide && (
        <GuidePreview
          fallback={
            activeChannel
              ? {
                  channel: activeChannel,
                  program: getNowPlaying(scheduleByChannel[activeChannel.id]),
                }
              : null
          }
          // Si el canal ya suena en el mini reproductor no se decodifica dos veces.
          allowVideo={!playingChannel}
          onPlay={onPlay}
          isFavorite={(id) => favoriteSet.has(id)}
          onToggleFavorite={onToggleFavorite}
        />
      )}
      {!wideGuide && (
        // Una sola fila: la guía tiene que acabar por encima de la barra
        // de pestañas (bajo su cristal el scroll iba a 25 fps). El título
        // sobra: la barra ya dice "TV en vivo".
        <div className="flex items-center gap-2.5">
          <h1 className="sr-only">{t("liveTV.title")}</h1>
          <div className="min-w-0 flex-1 sm:mr-auto sm:flex-none">
            <BrowseViewSwitch<PhoneView>
              label={t("liveTV.viewMode", { defaultValue: "Modo de vista" })}
              value={phoneView}
              onChange={setPhoneView}
              options={[
                { value: "now", label: t("liveTV.channelsTab", { defaultValue: "Canales" }) },
                { value: "guide", label: t("liveTV.tab.guide", { defaultValue: "Guía" }) },
              ]}
            />
          </div>
          <CategorySelect value={category} counts={counts} onChange={onCategoryChange} className="h-11 w-36 shrink-0 rounded-full px-4" />
        </div>
      )}
      {!wideGuide && phoneView === "now" ? (
        <NowList
          channels={channels}
          scheduleByChannel={scheduleByChannel}
          activeChannelId={playingChannel?.id}
          onPlay={onPlay}
          onInfo={onProgramDetail}
        />
      ) : (
        <EPGGrid
          channels={channels}
          scheduleByChannel={scheduleByChannel}
          activeChannelId={activeChannel?.id}
          header={wideGuide ? header : undefined}
          category={wideGuide ? category : undefined}
          counts={wideGuide ? counts : undefined}
          onCategoryChange={wideGuide ? onCategoryChange : undefined}
          customizeHref="/live-tv/customize"
          onSelectChannel={(ch) =>
            wideGuide
              ? pinGuide({ channel: ch, program: getNowPlaying(scheduleByChannel[ch.id]) })
              : onPlay(ch)
          }
          onSelectProgram={(ch, p) => {
            if (!wideGuide) return onProgramDetail(ch, p);
            const current = useGuideFocus.getState().pinned;
            const live = getNowPlaying([p]) !== null;
            if (live && current?.channel.id === ch.id && current.program?.start_time === p.start_time) {
              onPlay(ch);
            } else {
              pinGuide({ channel: ch, program: p });
            }
          }}
        />
      )}
    </div>
  );
}
