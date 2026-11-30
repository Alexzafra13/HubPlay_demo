import { AdminPageHeader } from "../AdminPageHeader";
import { SystemSettingsSection } from "./SystemSettingsSection";

// Reproducción — transcoding / hardware acceleration / direct play.
export default function PlaybackSettings() {
  return (
    <div>
      <AdminPageHeader section="playback" />
      <SystemSettingsSection groups={["streaming", "playback", "other"]} />
    </div>
  );
}
