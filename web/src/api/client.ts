import { Http, type AuthEventListener } from "./http";
import { adminApi } from "./endpoints/admin";
import { authApi } from "./endpoints/auth";
import { catalogApi } from "./endpoints/catalog";
import { federationApi } from "./endpoints/federation";
import { hubtvApi } from "./endpoints/hubtv";
import { livetvApi } from "./endpoints/livetv";
import { playbackApi } from "./endpoints/playback";
import { uploadsApi } from "./endpoints/uploads";
import { usersApi } from "./endpoints/users";

export function createApiClient(baseUrl: string) {
  const h = new Http(baseUrl);
  return {
    setAuthListener: (listener: AuthEventListener) => h.setAuthListener(listener),
    ...authApi(h),
    ...usersApi(h),
    ...catalogApi(h),
    ...playbackApi(h),
    ...livetvApi(h),
    ...hubtvApi(h),
    ...federationApi(h),
    ...uploadsApi(h),
    ...adminApi(h),
  };
}

export const api = createApiClient("/api/v1");
