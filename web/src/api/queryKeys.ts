// Centralised TanStack Query keys.
//
// Lives outside `hooks.ts` so the same keys can be referenced from
// every per-domain hooks file (e.g. media.ts invalidates
// queryKeys.libraries from a mutation it owns; iptv-admin.ts
// invalidates the same key after refreshing an M3U). Mutations cross
// domain boundaries on purpose — keeping keys central avoids the
// "two truths, one stale" problem that comes from each domain holding
// its own copy.
//
// Keys are `as const` tuples so TanStack's prefix-matching invalidation
// works as expected: `queryClient.invalidateQueries({ queryKey: ["items"] })`
// hits everything below items/* without listing each variant.

export const queryKeys = {
  me: ["me"] as const,
  users: ["users"] as const,
  userLibraryAccess: (userId: string) =>
    ["users", userId, "library-access"] as const,
  myUploads: (limit: number) => ["uploads", "mine", limit] as const,
  corsOrigins: ["admin", "cors-origins"] as const,
  addons: ["admin", "addons"] as const,
  addonTorrents: ["admin", "addon-torrents"] as const,
  sourceLanguages: ["admin", "source-languages"] as const,
  auditLog: (params: Record<string, unknown>) =>
    ["admin", "audit-log", params] as const,
  auditEventTypes: ["admin", "audit-log", "types"] as const,
  updateStatus: ["admin", "updates", "status"] as const,
  uploadBrowse: (libraryID: string, path: string) =>
    ["uploads", "browse", libraryID, path] as const,
  libraries: ["libraries"] as const,
  allLibraries: ["libraries", "all"] as const,
  library: (id: string) => ["libraries", id] as const,
  items: (params?: Record<string, unknown>) => ["items", params] as const,
  item: (id: string) => ["items", id] as const,
  itemChildren: (id: string) => ["items", id, "children"] as const,
  person: (id: string) => ["people", id] as const,
  studios: ["studios"] as const,
  studio: (slug: string) => ["studios", slug] as const,
  collections: ["collections"] as const,
  collection: (id: string) => ["collections", id] as const,
  search: (q: string) => ["search", q] as const,
  latestItems: (libraryId?: string) => ["items", "latest", libraryId] as const,
  continueWatching: ["continue-watching"] as const,
  nextUp: ["next-up"] as const,
  /** Prefijo de todo lo de canales: invalidarlo los refresca en todas partes. */
  channels: ["channels"] as const,
  allChannels: ["channels", "all"] as const,
  channelsOnAir: ["channels", "on-air"] as const,
  channel: (id: string) => ["channels", id] as const,
  channelSchedule: (id: string) => ["channels", id, "schedule"] as const,
  channelFavoriteIDs: ["channel-favorites", "ids"] as const,
  channelFavorites: ["channel-favorites", "list"] as const,
  channelGroups: (libraryId?: string) => ["channels", "groups", libraryId] as const,
  publicCountries: ["public-countries"] as const,
  epgCatalog: ["epg-catalog"] as const,
  libraryEPGSources: (libraryId: string) =>
    ["library-epg-sources", libraryId] as const,
  unhealthyChannels: (libraryId: string) =>
    ["unhealthy-channels", libraryId] as const,
  channelsWithoutEPG: (libraryId: string) =>
    ["channels-without-epg", libraryId] as const,
  channelHealthSummary: (libraryId: string) =>
    ["channel-health-summary", libraryId] as const,
  scheduledJobs: (libraryId: string) =>
    ["iptv-scheduled-jobs", libraryId] as const,
  continueWatchingChannels: ["continue-watching-channels"] as const,
  myPreferences: ["my-preferences"] as const,
  itemImages: (id: string) => ["items", id, "images"] as const,
  availableImages: (id: string, type?: string) =>
    ["items", id, "images", "available", type] as const,
  providers: ["providers"] as const,
  federationIdentity: ["federation", "identity"] as const,
  federationPeers: ["federation", "peers"] as const,
  federationInvites: ["federation", "invites"] as const,
  federationPeerShares: (peerID: string) => ["federation", "peers", peerID, "shares"] as const,
  // Notifications inbox (migration 049). El badge del header y el
  // dropdown comparten la misma queryKey - una sola consulta hidrata
  // ambos sitios.
  myNotifications: ["me", "notifications"] as const,
  myPeers: ["me", "peers"] as const,
  myPeerLibrariesUnified: ["me", "peers", "libraries-unified"] as const,
  myPeerLibraries: (peerID: string) => ["me", "peers", peerID, "libraries"] as const,
  myPeerItems: (peerID: string, libraryID: string, offset: number) =>
    ["me", "peers", peerID, "libraries", libraryID, "items", offset] as const,
  myPeerItem: (peerID: string, itemID: string) =>
    ["me", "peers", peerID, "items", itemID] as const,
  myPeerItemChildren: (peerID: string, itemID: string) =>
    ["me", "peers", peerID, "items", itemID, "children"] as const,
  myPeersSearch: (q: string) => ["me", "peers", "search", q] as const,
  myPeersRecent: ["me", "peers", "recent"] as const,
  myPeersContinueWatching: ["me", "peers", "continue-watching"] as const,
  myPeerItemProgress: (peerID: string, itemID: string) =>
    ["me", "peers", peerID, "items", itemID, "progress"] as const,
  health: ["health"] as const,
  homeLayout: ["home", "layout"] as const,
  homeHero: ["home", "hero"] as const,
  homeTrending: ["home", "trending"] as const,
  onlineHome: (lang: string, region: string) => ["home", "online", lang, region] as const,
  onlineContinue: ["home", "online-continue"] as const,
  onlineProgress: (type: string, id: string) => ["online", "progress", type, id] as const,
  onlineList: (addon: string, type: string, id: string, genre: string, lang: string, mode: "rail" | "all", region = "") =>
    ["home", "online", "list", addon, type, id, genre, lang, mode, region] as const,
  onlineSearch: (q: string, lang: string) => ["online", "search", q, lang] as const,
  onlineMeta: (type: string, id: string, lang: string) => ["online", "meta", type, id, lang] as const,
  onlineDownloads: ["online", "downloads"] as const,
  hubtvChannels: ["hubtv", "channels"] as const,
  hubtvAdminChannels: ["hubtv", "admin", "channels"] as const,
  genres: (type?: string) => ["genres", type ?? "all"] as const,
  onlineStreams: (type: string, id: string, anyLang = false) =>
    ["online", "streams", type, id, ...(anyLang ? ["any"] : [])] as const,
  homeRecommended: ["home", "recommended"] as const,
  homeBecauseYouWatched: ["home", "because-you-watched"] as const,
  homeLiveNow: ["home", "live-now"] as const,
  systemStats: ["system-stats"] as const,
  systemStorageDisks: ["system-storage", "disks"] as const,
  adminStreamSessions: ["admin-stream-sessions"] as const,
  systemSettings: ["system-settings"] as const,
  authKeys: ["auth-keys"] as const,
  setupStatus: ["setup-status"] as const,
  systemCapabilities: ["system-capabilities"] as const,
  browseDirectories: (path?: string) => ["browse", path] as const,
  browseLibraryDirectories: (path?: string) => ["browse-library", path] as const,
  trickplay: (itemId: string) => ["trickplay", itemId] as const,
  itemRecommendations: (itemId: string) =>
    ["items", itemId, "recommendations"] as const,
} as const;
