// Cuándo no cargar un tráiler: lo usan la portada de las fichas y las
// promos de HubPlay TV.

// sessionStorage key used to remember a session-wide dismissal of the
// hero trailer. Once the user clicks "Skip" on any trailer, every other
// trailer stays suppressed for the rest of the tab's lifetime — they
// already told us they don't want it; making them dismiss again on the
// next page would be hostile.
export const TRAILER_DISMISSED_KEY = "hubplay:trailers-dismissed";

// Whether the user opted out of trailers in this session. Reads on each
// call (cheap) so the post-dismissal check stays accurate after the
// flag is set.
function trailersDismissedThisSession(): boolean {
  try {
    return sessionStorage.getItem(TRAILER_DISMISSED_KEY) === "1";
  } catch {
    // Safari Private Mode and similar throw on storage access; treat
    // an inaccessible store the same as an empty one — don't suppress.
    return false;
  }
}

// shouldSkipTrailer collapses every "don't load video" condition into a
// single decision. We check at mount and never re-evaluate; if the user
// changes their reduced-motion preference mid-session a refresh picks
// it up.
//
// The cross-session opt-out (`playback.trailers_enabled` in user
// preferences) lives on the parent — we receive it as `userOptedOut`
// rather than reading it here so the decision tree stays declarative
// and the hook test surface is honest.
export function shouldSkipTrailer(userOptedOut: boolean): boolean {
  if (typeof window === "undefined") return true;
  if (userOptedOut) return true;
  if (trailersDismissedThisSession()) return true;

  // Respect prefers-reduced-motion. Autoplaying video for users who
  // explicitly asked the OS to dial back animation is exactly the kind
  // of thing that motion preference exists to prevent.
  if (window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) {
    return true;
  }

  // Save-Data and slow connections: don't burn the user's data plan on
  // a decorative preview. effectiveType comes from the Network
  // Information API, present in Chromium and stable enough for this
  // kind of soft heuristic. Absence of the API = we assume a normal
  // connection, which matches Safari/Firefox behaviour.
  const conn = (navigator as Navigator & {
    connection?: { saveData?: boolean; effectiveType?: string };
  }).connection;
  if (conn?.saveData) return true;
  if (conn?.effectiveType === "slow-2g" || conn?.effectiveType === "2g") {
    return true;
  }

  return false;
}
