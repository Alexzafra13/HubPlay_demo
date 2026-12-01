import type { FC } from "react";
import { useTranslation } from "react-i18next";
import { SheetRow, SheetSection } from "./BottomSheet";
import { SettingsIcon } from "./icons";
import { PickerButton } from "./PickerButton";

export type PlaybackMethod = "direct_play" | "direct_stream" | "transcode";

export interface QualityLevel {
  id: number;
  height: number;
  bitrate: number;
  label: string;
}

const PLAYBACK_RATES = [
  { value: 0.5, label: "0.5×" },
  { value: 0.75, label: "0.75×" },
  { value: 1.0, label: "1×" },
  { value: 1.25, label: "1.25×" },
  { value: 1.5, label: "1.5×" },
  { value: 2.0, label: "2×" },
];

interface SettingsButtonProps {
  qualityLevels: QualityLevel[];
  currentQuality: number;
  onQualityChange?: (id: number) => void;
  playbackRate: number;
  onPlaybackRateChange?: (rate: number) => void;
  playbackMethod?: PlaybackMethod;
  transcodeProfileLabel?: string;
  onOpenChange?: (open: boolean) => void;
}

/**
 * Ajustes: velocidad y calidad. El color del botón dice si el servidor
 * está transcodificando (ámbar) o sirviendo sin coste (verde).
 */
export const SettingsButton: FC<SettingsButtonProps> = ({
  qualityLevels,
  currentQuality,
  onQualityChange,
  playbackRate,
  onPlaybackRateChange,
  playbackMethod,
  transcodeProfileLabel,
  onOpenChange,
}) => {
  const { t } = useTranslation();
  const tint = playbackMethod ? (playbackMethod === "transcode" ? "warning" : "success") : undefined;

  let methodLabel: string | undefined;
  if (playbackMethod === "direct_play") methodLabel = t("playerControls.method.directPlay");
  else if (playbackMethod === "direct_stream") methodLabel = t("playerControls.method.directStream");
  else if (playbackMethod === "transcode") {
    methodLabel = transcodeProfileLabel
      ? t("playerControls.method.transcodeWithProfile", { profile: transcodeProfileLabel })
      : t("playerControls.method.transcode");
  }

  const hasQualityLadder = qualityLevels.length > 1 && !!onQualityChange;

  return (
    <PickerButton
      label={t("playerControls.settings")}
      icon={SettingsIcon}
      tint={tint}
      textLabel={methodLabel}
      textLabelClass="uppercase tracking-wider"
      onOpenChange={onOpenChange}
    >
      {(close) => (
        <>
          {methodLabel && (
            <div
              className={[
                "mx-2 my-2 rounded-[--radius-md] border px-3 py-2 text-xs font-medium",
                tint === "warning"
                  ? "border-warning/40 bg-warning/10 text-warning"
                  : "border-success/40 bg-success/10 text-success",
              ].join(" ")}
            >
              {methodLabel}
            </div>
          )}

          {onPlaybackRateChange && (
            <SheetSection title={t("playerControls.playbackRate")}>
              {PLAYBACK_RATES.map((r) => (
                <SheetRow
                  key={r.value}
                  selected={Math.abs(playbackRate - r.value) < 0.01}
                  label={r.label}
                  onClick={() => {
                    onPlaybackRateChange(r.value);
                    close();
                  }}
                />
              ))}
            </SheetSection>
          )}

          <SheetSection title={t("playerControls.quality")}>
            {hasQualityLadder ? (
              [{ id: -1, label: t("playerControls.qualityAuto") }, ...qualityLevels].map((l) => (
                <SheetRow
                  key={l.id}
                  selected={currentQuality === l.id}
                  label={l.label}
                  onClick={() => {
                    onQualityChange(l.id);
                    close();
                  }}
                />
              ))
            ) : (
              <div className="px-3 py-2 text-xs text-text-muted">
                {playbackMethod === "transcode"
                  ? t("playerControls.qualitySingleRung")
                  : t("playerControls.qualityNotApplicable")}
              </div>
            )}
          </SheetSection>
        </>
      )}
    </PickerButton>
  );
};
