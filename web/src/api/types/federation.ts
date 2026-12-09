// La clave pública y la huella no son secretas: los admins las comparan
// por otro canal antes de emparejar.
export interface FederationServerInfo {
  server_uuid: string;
  name: string;
  version: string;
  public_key: string; // base64
  pubkey_fingerprint: string; // "a8f3:k2m9:x4p1:c7e2"
  pubkey_words: string[]; // 6 palabras para confirmar de viva voz
  supported_scopes: string[];
  advertised_url: string;
  admin_contact?: string;
  avatar_color?: string;
  avatar_image_url?: string;
}

type FederationPeerStatus = "pending" | "paired" | "revoked";

export interface FederationPeer {
  id: string;
  server_uuid: string;
  name: string;
  base_url: string;
  status: FederationPeerStatus;
  fingerprint: string;
  public_key: string;
  created_at: string;
  paired_at?: string;
  last_seen_at?: string;
  last_seen_status_code?: number;
  revoked_at?: string;
  avatar_color?: string;
  avatar_image_url?: string;
}

export interface FederationInvite {
  id: string;
  code: string;
  expires_at: string;
  /** Lo que se comparte: URL + código + hash de nuestra clave. */
  link: string;
  base_url: string;
  /** "local" = solo accesible dentro de esta red. */
  reach: "public" | "local";
  https: boolean;
}

export interface FederationPendingRequest {
  id: string;
  /** incoming: nos quieren emparejar; outgoing: lo pedimos nosotros. */
  direction: "incoming" | "outgoing";
  peer_server_uuid: string;
  peer_name: string;
  peer_base_url: string;
  peer_public_key: string;
  peer_avatar_color?: string;
  peer_avatar_image_url?: string;
  fingerprint: string;
  fingerprint_words: string[];
  created_at: string;
  expires_at: string;
  status: "pending" | "accepted" | "declined" | "cancelled" | "expired";
  responded_at?: string;
}

// Download y livetv van desactivados por defecto: gastan disco y subida.
export interface FederationLibraryShare {
  id: string;
  peer_id: string;
  library_id: string;
  can_browse: boolean;
  can_play: boolean;
  can_download: boolean;
  can_livetv: boolean;
  created_at: string;
}

export interface FederationConnectedPeer {
  id: string;
  server_uuid: string;
  name: string;
  base_url: string;
  status: "paired";
  fingerprint: string;
}

export interface FederationRemoteLibrary {
  id: string;
  name: string;
  content_type: string;
  scopes: {
    can_browse: boolean;
    can_play: boolean;
    can_download: boolean;
    can_livetv: boolean;
  };
}

// poster_url apunta a nuestro servidor: el navegador nunca habla con el amigo.
export interface FederationRemoteItem {
  id: string;
  type: string;
  title: string;
  year?: number;
  overview?: string;
  poster_url?: string;
  backdrop_colors?: { vibrant?: string; muted?: string };
  /** Solo en temporadas y episodios (children). */
  season_number?: number;
  episode_number?: number;
  duration_ticks?: number;
}

export interface FederationRemoteItemsResponse {
  items: FederationRemoteItem[];
  total: number;
  from_cache: boolean;
}

export interface PeerStreamSessionResponse {
  // stream.PlaybackMethod del servidor de origen.
  strategy: "DirectPlay" | "DirectStream" | "Transcode";
  master_playlist_url: string;
  peer_session_id: string;
}

export interface FederationSearchHit {
  peer_id: string;
  peer_name: string;
  library_id: string;
  id: string;
  type: string;
  title: string;
  year?: number;
  overview?: string;
  poster_url?: string;
  backdrop_colors?: { vibrant?: string; muted?: string };
}

export interface FederationSearchResponse {
  hits: FederationSearchHit[];
}

export interface PeerItemProgress {
  item_id: string;
  peer_id: string;
  position_ticks: number;
  duration_ticks: number;
  completed: boolean;
  last_played_at?: string;
}

export interface PeerContinueWatchingItem {
  id: string;
  peer_id: string;
  peer_name: string;
  library_id: string;
  type: string;
  title: string;
  year?: number;
  overview?: string;
  poster_url?: string;
  position_ticks: number;
  duration_ticks: number;
  percentage: number;
  last_played_at: string;
  /** Solo episodios. */
  series_id?: string;
  series_title?: string;
  season_number?: number;
  episode_number?: number;
}

/** Con qué pinta el servidor el item en "Seguir viendo de tus amigos". */
export interface PeerProgressItem {
  library_id: string;
  type: string;
  title: string;
  series_id?: string;
  series_title?: string;
  season_number?: number;
  episode_number?: number;
}

/** Una biblioteca de un amigo, aplanada para la rejilla de /peers. */
export interface FederationUnifiedLibrary {
  peer_id: string;
  peer_name: string;
  peer_fingerprint: string;
  library_id: string;
  library_name: string;
  content_type: string;
  can_play: boolean;
  can_download: boolean;
  can_livetv: boolean;
}
