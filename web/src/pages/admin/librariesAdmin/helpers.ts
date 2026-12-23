// Pure helpers used by LibrariesAdmin and its sub-components.
// Constants live in `./constants.ts`; this file is for functions only
// so a future port (server-side validation, CLI tool) can import the
// data tables without dragging the React tree along.

import type { TFunction } from "i18next";
import type { PlaylistImport } from "@/api/hooks/iptv-admin";
import type { Library } from "@/api/types";

/** «120 canales importados. 3 canales no se pueden ver…» */
export function importSummary({ channels_imported, unplayable }: PlaylistImport, t: TFunction): string {
  const imported = t("admin.libraries.refreshM3USuccess", { count: channels_imported });
  if (unplayable === 0) return imported;
  return `${imported}. ${t("admin.libraries.refreshM3USkipped", { count: unplayable })}`;
}

// originLabel returns the secondary identity of a library: the source host
// for IPTV, the first filesystem path for media. Truncated on purpose —
// the full value lives in the tooltip (originTitle).
export function originLabel(lib: Library): string {
  if (lib.content_type === "livetv") {
    const url = originTitle(lib);
    if (!url) return "";
    try {
      return new URL(url).host;
    } catch {
      return url;
    }
  }
  const [first = "", ...rest] = lib.paths ?? [];
  return rest.length > 0 ? `${first} +${rest.length}` : first;
}

export function originTitle(lib: Library): string {
  if (lib.content_type === "livetv") return lib.m3u_url || lib.base_url || lib.tuner_url || "";
  return (lib.paths ?? []).join(", ");
}
