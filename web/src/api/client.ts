import { Http, type AuthEventListener } from "./http";
import { adminApi } from "./endpoints/admin";
import { authApi } from "./endpoints/auth";
import { catalogApi } from "./endpoints/catalog";
import { federationApi } from "./endpoints/federation";
import { livetvApi } from "./endpoints/livetv";
import { playbackApi } from "./endpoints/playback";
import { torrentApi } from "./endpoints/torrent";
import { uploadsApi } from "./endpoints/uploads";
import { usersApi } from "./endpoints/users";

/** Cliente de la API: núcleo HTTP (`http.ts`) más un fichero por área en `endpoints/`. */
export function createApiClient(baseUrl: string) {
  const h = new Http(baseUrl);
  return {
    /** Para sincronizar el estado de sesión (store de Zustand). */
    setAuthListener: (listener: AuthEventListener) => h.setAuthListener(listener),
    ...authApi(h),
    ...usersApi(h),
    ...catalogApi(h),
    ...playbackApi(h),
    ...livetvApi(h),
    ...federationApi(h),
    ...torrentApi(h),
    ...uploadsApi(h),
    ...adminApi(h),
  };
}

export const api = createApiClient("/api/v1");
