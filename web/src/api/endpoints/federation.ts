import { getHlsCapabilitiesHeader } from "../clientCapabilities";
import type {
  FederationConnectedPeer,
  FederationInvite,
  FederationLibraryShare,
  FederationPeer,
  FederationPendingRequest,
  FederationRemoteItem,
  FederationRemoteItemsResponse,
  FederationRemoteLibrary,
  FederationSearchResponse,
  FederationServerInfo,
  FederationUnifiedLibrary,
  PeerContinueWatchingItem,
  PeerItemProgress,
  PeerProgressItem,
  PeerStreamSessionResponse,
} from "../types";
import type { Http } from "../http";

export function federationApi(h: Http) {
  const peerSession = (peerId: string, sessionId: string) =>
    `/me/peers/${encodeURIComponent(peerId)}/stream/session/${encodeURIComponent(sessionId)}/subtitles`;

  return {
    // ─── Identidad de este servidor (admin) ───

    getServerIdentity: () => h.get<FederationServerInfo>("/admin/peers/identity"),
    updateServerIdentity: (input: { name: string; avatar_color: string }) =>
      h.put<FederationServerInfo>("/admin/peers/identity", input),
    uploadServerAvatar: (file: File) => {
      const form = new FormData();
      form.append("avatar", file);
      return h.post<FederationServerInfo>("/admin/peers/identity/avatar", form);
    },
    deleteServerAvatar: () => h.del("/admin/peers/identity/avatar"),

    // ─── Amigos (admin) ───

    listPeers: () => h.get<FederationPeer[]>("/admin/peers"),
    revokePeer: (id: string) => h.del(`/admin/peers/${id}`),
    refreshPeer: (id: string) => h.post<FederationPeer>(`/admin/peers/${id}/refresh`),

    listPairingRequests: () => h.get<FederationPendingRequest[]>("/admin/peers/pairing-requests"),
    acceptPairingRequest: (id: string) =>
      h.post<FederationPeer>(`/admin/peers/pairing-requests/${id}/accept`),
    declinePairingRequest: (id: string) => h.post(`/admin/peers/pairing-requests/${id}/decline`),
    cancelPairingRequest: (id: string) => h.del(`/admin/peers/pairing-requests/${id}`),

    /** Quién envía la invitación; el servidor comprueba su clave. */
    inspectInviteLink: (link: string) =>
      h.post<FederationServerInfo>("/admin/peers/invite-link/inspect", { link }),
    acceptInviteLink: (link: string) => h.post<FederationPeer>("/admin/peers/invite-link/accept", { link }),
    listInvites: () => h.get<FederationInvite[]>("/admin/peers/invites"),
    generateInvite: () => h.post<FederationInvite>("/admin/peers/invites", {}),

    listPeerShares: (peerID: string) => h.get<FederationLibraryShare[]>(`/admin/peers/${peerID}/shares`),
    createPeerShare: (
      peerID: string,
      data: { library_id: string; can_browse: boolean; can_play: boolean; can_download: boolean; can_livetv: boolean },
    ) => h.post<FederationLibraryShare>(`/admin/peers/${peerID}/shares`, data),
    deletePeerShare: (peerID: string, shareID: string) => h.del(`/admin/peers/${peerID}/shares/${shareID}`),

    // ─── Contenido de los amigos (usuario) ───

    listMyPeers: () => h.get<FederationConnectedPeer[]>("/me/peers"),
    listAllPeerLibraries: () => h.get<FederationUnifiedLibrary[]>("/me/peers/libraries"),
    browsePeerLibraries: (peerID: string) => h.get<FederationRemoteLibrary[]>(`/me/peers/${peerID}/libraries`),
    browsePeerItems: (peerID: string, libraryID: string, opts: { offset?: number; limit?: number } = {}) =>
      h.get<FederationRemoteItemsResponse>(`/me/peers/${peerID}/libraries/${libraryID}/items`, {
        offset: opts.offset,
        limit: opts.limit,
      }),
    /** Un solo elemento, esté en la página del catálogo que esté. */
    getPeerItem: (peerID: string, itemID: string) =>
      h.get<FederationRemoteItem>(`/me/peers/${encodeURIComponent(peerID)}/items/${encodeURIComponent(itemID)}`),
    /** Temporadas de una serie o episodios de una temporada (sin caché). */
    browsePeerItemChildren: (peerID: string, itemID: string) =>
      h.get<{ items: FederationRemoteItem[]; total: number }>(
        `/me/peers/${encodeURIComponent(peerID)}/items/${encodeURIComponent(itemID)}/children`,
      ),
    refreshPeerLibrary: (peerID: string, libraryID: string) =>
      h.post(`/me/peers/${peerID}/libraries/${libraryID}/refresh`),

    /** Búsqueda en todos los amigos; el que falla o tarda (>2 s) se omite. */
    searchPeers: (q: string, perPeerLimit?: number) =>
      h.get<FederationSearchResponse>("/me/peers/search", { q, limit: perPeerLimit }),
    getPeerRecent: (perPeerLimit?: number) =>
      h.get<FederationSearchResponse>("/me/peers/recent", { limit: perPeerLimit }),

    // ─── Reproducción remota ───

    /** Devuelve la playlist en nuestro origen: el navegador nunca ve la URL del amigo. */
    startPeerStreamSession: (peerID: string, itemID: string) =>
      h.post<PeerStreamSessionResponse>(`/me/peers/${peerID}/stream/${itemID}/session`, {}, {
        capabilities: getHlsCapabilitiesHeader(), // un amigo solo sirve HLS
      }),

    listFederatedSubtitles: (peerId: string, sessionId: string) =>
      h.get<
        Array<{ index: number; codec: string; language: string; title: string; forced: boolean; default: boolean }>
      >(peerSession(peerId, sessionId)),

    federatedSubtitleURL: (peerId: string, sessionId: string, trackIndex: number) =>
      h.url(`${peerSession(peerId, sessionId)}/${trackIndex}`),

    // Progreso de items remotos: va a federation_progress, no a user_data.
    getPeerItemProgress: (peerID: string, itemID: string) =>
      h.get<PeerItemProgress>(`/me/peers/${peerID}/items/${itemID}/progress`),
    updatePeerItemProgress: async (
      peerID: string,
      itemID: string,
      data: { position_ticks: number; duration_ticks?: number; completed?: boolean; item?: PeerProgressItem },
      options: { keepalive?: boolean } = {},
    ) => {
      await h.post(`/me/peers/${peerID}/items/${itemID}/progress`, data, { keepalive: options.keepalive });
    },
    getPeerContinueWatching: (limit?: number) =>
      h.get<PeerContinueWatchingItem[]>("/me/peers/continue-watching", { limit }),
  };
}
