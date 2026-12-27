import type { FC } from "react";
import { useTranslation } from "react-i18next";
import type { MediaStream } from "@/api/types";

interface MediaMetaProps {
  streams: MediaStream[];
}

function getResolutionLabel(stream: MediaStream): string | null {
  if (stream.height == null) return null;
  // Una película panorámica recorta el alto: 3840×1600 es 4K, no 1440p.
  const height = Math.max(stream.height, Math.round(((stream.width ?? 0) * 9) / 16));
  if (height >= 2160) return "4K";
  if (height >= 1440) return "1440p";
  if (height >= 1080) return "1080p";
  if (height >= 720) return "720p";
  if (height >= 480) return "480p";
  return `${height}p`;
}

function getChannelLayout(channels: number | null): string | null {
  if (channels == null) return null;
  if (channels === 8) return "7.1";
  if (channels === 6) return "5.1";
  if (channels === 2) return "Stereo";
  if (channels === 1) return "Mono";
  return `${channels}ch`;
}

// Info técnica del medio en la portada: resolución, HDR, códec de vídeo,
// audio por defecto y subtítulos. Etiquetas pequeñas con borde, como las
// de las tiendas de vídeo.
const MediaMeta: FC<MediaMetaProps> = ({ streams }) => {
  const { t } = useTranslation();
  const videoStream = streams.find((s) => s.type === "video");
  const audioStreams = streams.filter((s) => s.type === "audio");
  const subtitleCount = streams.filter((s) => s.type === "subtitle").length;
  const defaultAudio = audioStreams.find((s) => s.is_default) ?? audioStreams[0];

  const badges: { label: string; key: string }[] = [];

  if (videoStream) {
    const resolution = getResolutionLabel(videoStream);
    if (resolution) badges.push({ label: resolution, key: "resolution" });
    if (videoStream.hdr_type) badges.push({ label: videoStream.hdr_type, key: "hdr" });
    badges.push({ label: videoStream.codec.toUpperCase(), key: "video" });
  }

  if (defaultAudio) {
    const codec = defaultAudio.codec.toUpperCase();
    const channels = getChannelLayout(defaultAudio.channels);
    badges.push({ label: channels ? `${codec} ${channels}` : codec, key: "audio" });
  }
  if (audioStreams.length > 1) {
    badges.push({ label: t("itemDetail.audioTracks", { count: audioStreams.length }), key: "audios" });
  }

  if (subtitleCount > 0) {
    badges.push({ label: t("itemDetail.subtitleTracks", { count: subtitleCount }), key: "subtitles" });
  }

  if (badges.length === 0) return null;

  return (
    <div
      aria-label={t("itemDetail.mediaInfo")}
      className="flex flex-wrap items-center justify-center gap-1.5 md:justify-start"
    >
      {badges.map(({ label, key }) => (
        <span
          key={key}
          className="rounded-[5px] border border-white/30 bg-black/20 px-1.5 py-0.5 text-[11px] font-semibold uppercase leading-4 tracking-wide text-white/85"
        >
          {label}
        </span>
      ))}
    </div>
  );
};

export { MediaMeta };
