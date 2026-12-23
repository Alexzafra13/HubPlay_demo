import type { RefObject } from "react";
import { api } from "@/api/client";
import type { useFederatedSubs } from "@/hooks/useFederatedSubs";
import type { VideoPlayerProps } from "./videoPlayerProps";

type PlayerVideoProps = Pick<VideoPlayerProps, "itemId" | "peerId" | "peerStreamSessionId" | "subtitleStreams"> &
  Pick<ReturnType<typeof useFederatedSubs>, "federatedSubs" | "activeFederatedSubIndex"> & {
    videoRef: RefObject<HTMLVideoElement | null>;
    activeLocalSubIndex: number | null;
    onToggleFullscreen: () => void;
  };

/**
 * El <video> con el subtítulo externo activo como <track>: el navegador lee
 * el WebVTT y useSubtitleOverlay lo pinta, y lo reconoce por el prefijo de
 * su `label` ("Federated:" / "Local:").
 */
export function PlayerVideo({
  videoRef,
  itemId,
  peerId,
  peerStreamSessionId,
  federatedSubs,
  activeFederatedSubIndex,
  activeLocalSubIndex,
  subtitleStreams,
  onToggleFullscreen,
}: PlayerVideoProps) {
  return (
    <video
      ref={videoRef}
      className="absolute inset-0 size-full object-contain"
      playsInline
      // PiP sí (atajo `p`); se ocultan descargar y reproducción remota.
      controlsList="nodownload noremoteplayback"
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => {
        e.stopPropagation();
        onToggleFullscreen();
      }}
    >
      {peerId &&
        peerStreamSessionId &&
        activeFederatedSubIndex !== null &&
        federatedSubs[activeFederatedSubIndex] && (
          <track
            key={`fed:${federatedSubs[activeFederatedSubIndex].index}`}
            kind="subtitles"
            srcLang={federatedSubs[activeFederatedSubIndex].language}
            label={`Federated:${federatedSubs[activeFederatedSubIndex].language || activeFederatedSubIndex}`}
            src={api.federatedSubtitleURL(
              peerId,
              peerStreamSessionId,
              federatedSubs[activeFederatedSubIndex].index,
            )}
          />
        )}
      {activeLocalSubIndex !== null && (
        <track
          key={`local:${activeLocalSubIndex}`}
          kind="subtitles"
          srcLang={
            subtitleStreams?.find((s) => s.index === activeLocalSubIndex)
              ?.language ?? ""
          }
          label={`Local:${activeLocalSubIndex}`}
          src={api.subtitleTrackURL(itemId, activeLocalSubIndex)}
        />
      )}
    </video>
  );
}
