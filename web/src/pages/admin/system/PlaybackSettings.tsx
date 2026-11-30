import { AdminPageHeader } from "../AdminPageHeader";
import { FfmpegFact } from "./ServerFacts";
import { SystemSettingsSection } from "./SystemSettingsSection";

// Reproducción — transcoding / hardware acceleration / direct play.
export default function PlaybackSettings() {
  return (
    <div>
      <AdminPageHeader section="playback" />
      <div className="mb-6">
        <FfmpegFact />
      </div>
      <SystemSettingsSection groups={["streaming", "playback", "other"]} />
    </div>
  );
}
