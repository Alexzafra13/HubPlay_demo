import type { DetailedError, UploadOptions } from "tus-js-client";

// tus manda cada PATCH con la cookie de acceso, que caduca a los 15 min,
// y por defecto no reintenta los 4xx: una subida más larga moría con 401
// a mitad. Ante un 401 se refresca el token (una vez para todos los
// reintentos en vuelo) y se reintenta; el resto, como el default de tus.
export function tusAuthRetry(
  refresh: () => Promise<unknown>,
): Pick<UploadOptions, "onShouldRetry" | "onBeforeRequest"> {
  let pending: Promise<void> | null = null;
  return {
    onShouldRetry(err: DetailedError) {
      const status = err.originalResponse?.getStatus() ?? 0;
      if (status === 401) {
        pending ??= refresh()
          .then(
            () => undefined,
            () => undefined,
          )
          .then(() => {
            pending = null;
          });
        return true;
      }
      const clientError = status >= 400 && status < 500 && status !== 409 && status !== 423;
      return !clientError && navigator.onLine;
    },
    async onBeforeRequest() {
      if (pending) await pending;
    },
  };
}
