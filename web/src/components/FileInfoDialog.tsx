import { useTranslation } from "react-i18next";
import type { ItemDetail } from "@/api/types";
import { Modal } from "@/components/common/Modal";
import { buildPickerTracksFromDB, languageLabel } from "@/components/player/audioTracks";
import { FileFacts } from "./FileFacts";

/** "Información del archivo": qué fichero es y qué pistas lleva. */
export function FileInfoDialog({ isOpen, onClose, item }: { isOpen: boolean; onClose: () => void; item: ItemDetail }) {
  const { t, i18n } = useTranslation();
  const locale = i18n.language.startsWith("es") ? "es" : "en";
  const of = (type: string) => item.media_streams.filter((s) => s.type === type);
  const rows: [string, string[]][] = [
    [t("fileInfo.video"), of("video").map((s) => [s.codec.toUpperCase(), s.hdr_type].filter(Boolean).join(" · "))],
    [t("itemDetail.audio"), buildPickerTracksFromDB(item.media_streams, locale, t("itemDetail.trackDefault")).map((a) => a.name)],
    [
      t("itemDetail.subtitles"),
      of("subtitle").map((s) =>
        [languageLabel(s.language, locale), s.title, s.codec.toUpperCase()].filter(Boolean).join(" · "),
      ),
    ],
  ];

  return (
    <Modal isOpen={isOpen} onClose={onClose} title={t("itemKebab.fileInfo")}>
      <div className="flex flex-col gap-4 text-sm">
        <FileFacts item={item} />
        <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-3">
          {rows
            .filter(([, tracks]) => tracks.length > 0)
            .map(([name, tracks]) => (
              <div key={name} className="contents">
                <dt className="text-text-muted">{name}</dt>
                <dd className="min-w-0 space-y-1 break-words">
                  {tracks.map((track, i) => (
                    <p key={i}>{track}</p>
                  ))}
                </dd>
              </div>
            ))}
        </dl>
      </div>
    </Modal>
  );
}
