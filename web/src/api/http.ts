import type { ApiErrorBody, AuthResponse } from "./types";
import { ApiError } from "./types";
import { CAPABILITIES_HEADER, getClientCapabilitiesHeader } from "./clientCapabilities";

const USER_KEY = "hubplay_user";

export function clearStoredUser() {
  localStorage.removeItem(USER_KEY);
}

/** El servidor ha dicho que la sesión no vale. Saturado (429), caído o sin
 *  red no es eso: la sesión sigue ahí y se vuelve a intentar luego. */
export function sessionRejected(err: unknown): boolean {
  return err instanceof ApiError && err.status < 500 && err.status !== 429;
}

export function getCookie(name: string): string | undefined {
  const match = document.cookie.match(new RegExp(`(?:^|; )${name}=([^;]*)`));
  return match ? decodeURIComponent(match[1]) : undefined;
}

export type Params = Record<string, string | number | boolean | undefined>;

interface RequestOptions {
  params?: Params;
  body?: unknown;
  /** Sobrevive al cierre de la página. Máx. 64 KB. */
  keepalive?: boolean;
  /** Devuelve el Response sin leer (descargas y streams NDJSON). */
  raw?: boolean;
  /** false: un 5xx es una respuesta, no un fallo pasajero (no reintentar). */
  retry?: boolean;
  /** Cancela la petición (React Query la aborta si ya no hace falta). */
  signal?: AbortSignal;
  /** Espera a las cabeceras más de lo normal (arrancar un torrent). */
  timeoutMs?: number;
  /** Capacidades a declarar en vez de las del navegador. */
  capabilities?: string | null;
}

type Extra = Omit<RequestOptions, "body">;

// Sin timeout, iOS deja colgadas las peticiones al pasar a segundo plano o
// cambiar de red y la UI se queda en "Cargando…" para siempre. Solo cubre
// hasta recibir las cabeceras: los streams largos no se cortan.
const REQUEST_TIMEOUT_MS = 30_000;
const MAX_RETRIES = 2;

async function fetchWithTimeout(url: string, init: RequestInit, outer?: AbortSignal, timeoutMs = REQUEST_TIMEOUT_MS): Promise<Response> {
  const controller = new AbortController();
  const id = setTimeout(() => controller.abort(), timeoutMs);
  const cancel = () => controller.abort(outer?.reason);
  if (outer?.aborted) cancel();
  outer?.addEventListener("abort", cancel);
  try {
    return await fetch(url, { ...init, signal: controller.signal });
  } finally {
    clearTimeout(id);
    outer?.removeEventListener("abort", cancel);
  }
}

async function unwrap<T>(res: Response): Promise<T> {
  if (res.status === 204) return undefined as T;
  const json: unknown = await res.json();
  // Todas las respuestas van en {"data": ...}.
  if (json && typeof json === "object" && "data" in json) return json.data as T;
  return json as T;
}

async function toApiError(res: Response): Promise<ApiError> {
  let body: ApiErrorBody | undefined;
  try {
    body = (await res.json()) as ApiErrorBody;
  } catch {
    // Cuerpo no JSON (proxy, SPA): se usa el genérico.
  }
  // Un JSON sin "error" (p. ej. de un proxy) también cae al genérico.
  if (!body?.error) {
    body = { error: { code: "unknown_error", message: res.statusText || "An unknown error occurred" } };
  }
  return new ApiError(res.status, body);
}

function sessionExpired(): ApiError {
  return new ApiError(401, { error: { code: "session_expired", message: "Session expired" } });
}

export interface AuthEventListener {
  onTokenRefresh?: (accessToken: string, refreshToken: string) => void;
  onAuthFailure?: () => void;
}

export class Http {
  private authListener: AuthEventListener = {};
  // Un único refresco en vuelo: si varias queries reciben 401 a la vez,
  // todas esperan al mismo y se avisa de fallo una sola vez.
  private refreshInFlight: Promise<AuthResponse> | null = null;

  private readonly baseUrl: string;

  constructor(baseUrl: string) {
    this.baseUrl = baseUrl;
  }

  setAuthListener(listener: AuthEventListener) {
    this.authListener = listener;
  }

  url(path: string): string {
    return `${this.baseUrl}${path}`;
  }

  get<T>(path: string, params?: Params, extra?: Omit<Extra, "params">): Promise<T> {
    return this.request<T>("GET", path, { ...extra, params });
  }

  post<T = void>(path: string, body?: unknown, extra?: Extra): Promise<T> {
    return this.request<T>("POST", path, { ...extra, body });
  }

  put<T = void>(path: string, body?: unknown, extra?: Extra): Promise<T> {
    return this.request<T>("PUT", path, { ...extra, body });
  }

  patch<T = void>(path: string, body?: unknown): Promise<T> {
    return this.request<T>("PATCH", path, { body });
  }

  del<T = void>(path: string, extra?: Extra): Promise<T> {
    return this.request<T>("DELETE", path, extra);
  }

  async request<T>(method: string, path: string, options: RequestOptions = {}): Promise<T> {
    const { params, body, keepalive, raw, retry = true, signal, timeoutMs, capabilities = getClientCapabilitiesHeader() } = options;

    let url = this.url(path);
    if (params) {
      const qs = new URLSearchParams();
      for (const [key, value] of Object.entries(params)) {
        if (value !== undefined && value !== null) qs.set(key, String(value));
      }
      const query = qs.toString();
      if (query) url += `?${query}`;
    }

    const headers: Record<string, string> = {};
    // Con FormData el navegador pone el Content-Type con su boundary.
    const isFormData = typeof FormData !== "undefined" && body instanceof FormData;
    if (body !== undefined && !isFormData) headers["Content-Type"] = "application/json";
    const serializedBody: BodyInit | undefined =
      body === undefined ? undefined : isFormData ? body : JSON.stringify(body);

    // Para que el servidor elija entre direct play, remux o transcode.
    if (capabilities) headers[CAPABILITIES_HEADER] = capabilities;

    // CSRF de doble envío: la cookie la pone el servidor.
    if (method !== "GET" && method !== "HEAD") {
      const csrf = getCookie("hubplay_csrf");
      if (csrf) headers["X-CSRF-Token"] = csrf;
    }

    const init: RequestInit = { method, headers, credentials: "include", body: serializedBody, keepalive };

    // Reintento con backoff (500 ms, 1 s): errores de red con cualquier
    // método (no llegó al servidor) y 5xx solo en GET.
    let response: Response;
    for (let attempt = 0; ; attempt++) {
      try {
        response = await fetchWithTimeout(url, init, signal, timeoutMs);
        if (response.status < 500 || method !== "GET" || !retry || attempt >= MAX_RETRIES) break;
      } catch (err) {
        if (attempt >= MAX_RETRIES || !retry || signal?.aborted) throw err;
      }
      await new Promise((r) => setTimeout(r, 500 * 2 ** attempt));
    }

    if (response.status === 401 && path !== "/auth/refresh" && path !== "/auth/login") {
      const err = await toApiError(response);
      // PIN o clave actual errónea: la sesión sigue viva.
      if (err.code === "INVALID_CREDENTIALS") throw err;
      const retry = await this.refresh().then(
        () => fetchWithTimeout(url, init, signal, timeoutMs),
        (e: unknown) => {
          if (sessionRejected(e)) return undefined;
          throw e;
        },
      );
      // Solo es sesión caducada si rechazan el refresco o el reintento
      // vuelve a dar 401; otro error es el de la propia petición.
      if (!retry || retry.status === 401) {
        clearStoredUser();
        this.authListener.onAuthFailure?.();
        throw sessionExpired();
      }
      response = retry;
    }

    if (!response.ok) throw await toApiError(response);
    if (raw) return response as T;
    return unwrap<T>(response);
  }

  refresh(): Promise<AuthResponse> {
    if (this.refreshInFlight) return this.refreshInFlight;
    const inflight = this.post<AuthResponse>("/auth/refresh", {}).then((data) => {
      this.authListener.onTokenRefresh?.(data.access_token, data.refresh_token);
      return data;
    });
    this.refreshInFlight = inflight;
    // then(clear, clear) y no finally(): finally crea otra promesa que
    // repite el rechazo y nadie la espera (unhandled rejection).
    const clear = () => {
      if (this.refreshInFlight === inflight) this.refreshInFlight = null;
    };
    inflight.then(clear, clear);
    return inflight;
  }
}
