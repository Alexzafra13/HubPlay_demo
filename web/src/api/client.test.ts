import { describe, it, expect, beforeEach, vi } from "vitest";
import { createApiClient } from "./client";
import { ApiError } from "./types";

function mockFetch(
  body: unknown,
  status = 200,
  ok = true,
): ReturnType<typeof vi.fn> {
  return vi.fn().mockResolvedValue({
    ok,
    status,
    statusText: status === 401 ? "Unauthorized" : "OK",
    json: () => Promise.resolve(body),
  });
}

describe("ApiClient", () => {
  let client: ReturnType<typeof createApiClient>;

  beforeEach(() => {
    client = createApiClient("http://test/api/v1");
    localStorage.clear();
    vi.restoreAllMocks();
  });

  it("un 502 de /addons/play no se reintenta: es 'prueba la siguiente fuente'", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const fetch = mockFetch({ error: { code: "SOURCE_FAILED", message: "x" } }, 502, false);
    vi.stubGlobal("fetch", fetch);
    await expect(client.addonPlay("k1")).rejects.toBeInstanceOf(ApiError);
    expect(fetch).toHaveBeenCalledTimes(1);

    // Otra GET sí se reintenta (fallo pasajero).
    fetch.mockClear();
    const p = client.getHealth().catch(() => {});
    await vi.advanceTimersByTimeAsync(2000);
    await p;
    expect(fetch).toHaveBeenCalledTimes(3);
    vi.useRealTimers();
  });

  it("bajar la guía no se corta a los 30 s", async () => {
    vi.useFakeTimers();
    let aborted = false;
    vi.stubGlobal(
      "fetch",
      vi.fn((_: string, init: RequestInit) => new Promise((_res, rej) => {
        init.signal?.addEventListener("abort", () => {
          aborted = true;
          rej(new DOMException("aborted", "AbortError"));
        });
      })),
    );
    client.refreshEPG("lib").catch(() => {});
    client.runScheduledJobNow("lib", "epg_refresh").catch(() => {});
    await vi.advanceTimersByTimeAsync(5 * 60_000);
    expect(aborted).toBe(false);
    await vi.advanceTimersByTimeAsync(6 * 60_000);
    expect(aborted).toBe(true);
    vi.useRealTimers();
  });

  it("la búsqueda se puede cancelar", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((_: string, init: RequestInit) => new Promise((_res, rej) => {
        init.signal?.addEventListener("abort", () => rej(new DOMException("aborted", "AbortError")));
      })),
    );
    const ctl = new AbortController();
    const p = client.searchOnline("dune", "es", ctl.signal);
    ctl.abort();
    await expect(p).rejects.toThrow();
  });

  it("sends GET with credentials include", async () => {
    const fetch = mockFetch({ status: "ok" });
    vi.stubGlobal("fetch", fetch);

    await client.getHealth();

    expect(fetch).toHaveBeenCalledWith(
      "http://test/api/v1/health",
      expect.objectContaining({
        method: "GET",
        credentials: "include",
      }),
    );
  });

  it("does not set Authorization header (cookies handle auth)", async () => {
    const fetch = mockFetch({ needs_setup: true });
    vi.stubGlobal("fetch", fetch);

    await client.getSetupStatus();

    const callHeaders = fetch.mock.calls[0][1].headers;
    expect(callHeaders.Authorization).toBeUndefined();
  });

  it("login returns auth data without storing tokens in localStorage", async () => {
    const authResp = {
      access_token: "at",
      refresh_token: "rt",
      expires_in: 900,
      user: { id: "1", username: "admin", display_name: "A", role: "admin", created_at: "" },
    };
    vi.stubGlobal("fetch", mockFetch(authResp));

    const result = await client.login("admin", "pass");

    expect(result.access_token).toBe("at");
    // Tokens should NOT be stored in localStorage
    expect(localStorage.getItem("hubplay_access_token")).toBeNull();
    expect(localStorage.getItem("hubplay_refresh_token")).toBeNull();
  });

  it("throws ApiError on non-ok response", async () => {
    const errorBody = { error: { code: "unauthorized", message: "Bad creds" } };
    vi.stubGlobal("fetch", mockFetch(errorBody, 401, false));

    await expect(client.login("x", "y")).rejects.toThrow(ApiError);
    await expect(client.login("x", "y")).rejects.toMatchObject({
      status: 401,
      code: "unauthorized",
    });
  });

  it("handles 204 No Content", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({ ok: true, status: 204, json: () => Promise.reject() }),
    );

    const result = await client.scanLibrary("lib-1");
    expect(result).toBeUndefined();
  });

  it("appends query params correctly", async () => {
    const fetch = mockFetch({ items: [], total: 0, offset: 0, limit: 20 });
    vi.stubGlobal("fetch", fetch);

    await client.searchItems("test query", "movie", 10);

    const url = fetch.mock.calls[0][0] as string;
    expect(url).toContain("q=test+query");
    expect(url).toContain("type=movie");
    expect(url).toContain("limit=10");
  });

  it("calls onTokenRefresh listener after successful refresh", async () => {
    const authResp = {
      access_token: "new-at",
      refresh_token: "new-rt",
      expires_in: 900,
      user: { id: "1", username: "admin", display_name: "A", role: "admin", created_at: "" },
    };
    vi.stubGlobal("fetch", mockFetch(authResp));

    const onTokenRefresh = vi.fn();
    client.setAuthListener({ onTokenRefresh });

    await client.refresh();

    expect(onTokenRefresh).toHaveBeenCalledWith("new-at", "new-rt");
  });

  it("coalesces concurrent refresh calls into a single network request", async () => {
    const authResp = {
      access_token: "new-at",
      refresh_token: "new-rt",
      expires_in: 900,
      user: { id: "1", username: "admin", display_name: "A", role: "admin", created_at: "" },
    };

    // Stall the response so multiple callers pile onto the same in-flight
    // promise before any of them resolves.
    let resolveFetch!: (value: unknown) => void;
    const fetchMock = vi.fn().mockImplementation(
      () =>
        new Promise((resolve) => {
          resolveFetch = resolve;
        }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const onTokenRefresh = vi.fn();
    client.setAuthListener({ onTokenRefresh });

    // Fire five concurrent refreshes BEFORE the network call completes.
    const promises = [
      client.refresh(),
      client.refresh(),
      client.refresh(),
      client.refresh(),
      client.refresh(),
    ];

    // Exactly one fetch should have been issued.
    expect(fetchMock).toHaveBeenCalledTimes(1);

    // Now release the response and check every caller observed it.
    resolveFetch({
      ok: true,
      status: 200,
      json: () => Promise.resolve(authResp),
    });

    const results = await Promise.all(promises);
    expect(results).toHaveLength(5);
    for (const r of results) {
      expect(r.access_token).toBe("new-at");
    }

    // Listener fired exactly once even though five callers awaited.
    expect(onTokenRefresh).toHaveBeenCalledTimes(1);

    // After settling, a fresh refresh starts a new network call.
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue({
        ok: true,
        status: 200,
        json: () => Promise.resolve(authResp),
      }),
    );
    await client.refresh();
    // The second listener call comes from the post-settlement refresh.
    expect(onTokenRefresh).toHaveBeenCalledTimes(2);
  });

  it("calls onAuthFailure on 401 when refresh fails", async () => {
    // First call: 401, second call (refresh): also fails
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce({
        ok: false,
        status: 401,
        statusText: "Unauthorized",
        json: () => Promise.resolve({ error: { code: "expired", message: "Token expired" } }),
      })
      .mockResolvedValueOnce({
        ok: false,
        status: 401,
        statusText: "Unauthorized",
        json: () => Promise.resolve({ error: { code: "TOKEN_EXPIRED", message: "expired" } }),
      });

    vi.stubGlobal("fetch", fetchMock);

    const onAuthFailure = vi.fn();
    client.setAuthListener({ onAuthFailure });

    await expect(client.getMe()).rejects.toThrow(ApiError);
    expect(onAuthFailure).toHaveBeenCalledOnce();
  });

  // Recargar con el servidor saturado o reiniciándose cerraba la sesión.
  it("si el refresco falla de forma pasajera, no cierra la sesión", async () => {
    localStorage.setItem("hubplay_user", "{}");
    const res = (status: number) => ({
      ok: false,
      status,
      statusText: "",
      json: () => Promise.resolve({ error: { code: "X", message: "x" } }),
    });
    for (const status of [429, 502]) {
      vi.stubGlobal("fetch", vi.fn().mockResolvedValueOnce(res(401)).mockResolvedValueOnce(res(status)));
      const onAuthFailure = vi.fn();
      client.setAuthListener({ onAuthFailure });

      await expect(client.getMe()).rejects.toMatchObject({ status });
      expect(onAuthFailure).not.toHaveBeenCalled();
      expect(localStorage.getItem("hubplay_user")).not.toBeNull();
    }
  });

  it("does not call onAuthFailure on non-401 errors", async () => {
    vi.stubGlobal(
      "fetch",
      mockFetch({ error: { code: "not_found", message: "Not found" } }, 404, false),
    );

    const onAuthFailure = vi.fn();
    client.setAuthListener({ onAuthFailure });

    await expect(client.getItem("x")).rejects.toThrow(ApiError);
    expect(onAuthFailure).not.toHaveBeenCalled();
  });

  it("logout clears user from localStorage even if API fails", async () => {
    localStorage.setItem("hubplay_user", '{"id":"1"}');

    vi.stubGlobal(
      "fetch",
      vi.fn().mockRejectedValue(new Error("network")),
    );

    await expect(client.logout()).rejects.toThrow();
    expect(localStorage.getItem("hubplay_user")).toBeNull();
  });

  it("getBulkSchedule sends channels via POST body, not GET query", async () => {
    // A library with hundreds of channels produces a query string long
    // enough to hit a 414 at common reverse-proxy defaults; switching
    // to POST moves the payload into the body and sidesteps it.
    const fetch = mockFetch({ data: { "c-1": [], "c-2": [] } });
    vi.stubGlobal("fetch", fetch);

    await client.getBulkSchedule(["c-1", "c-2"], "desde", "hasta");

    const [url, init] = fetch.mock.calls[0];
    expect(url).toBe("http://test/api/v1/channels/schedule");
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({
      channels: ["c-1", "c-2"],
      from: "desde",
      to: "hasta",
    });
  });

  it("getBulkSchedule short-circuits on empty channel list (no fetch)", async () => {
    const fetch = mockFetch({});
    vi.stubGlobal("fetch", fetch);

    const result = await client.getBulkSchedule([], "desde", "hasta");
    expect(result).toEqual({});
    expect(fetch).not.toHaveBeenCalled();
  });

  it("getBulkSchedule chunks oversized lists into 1000-channel batches and merges results", async () => {
    // Backends commonly cap bulk requests around 5000 channels; libraries
    // larger than that used to crash the page with TOO_MANY_CHANNELS.
    // The client now splits into batches of 1000 and merges the responses
    // — this test pins both the batch size and the merge contract.
    const ids = Array.from({ length: 2500 }, (_, i) => `c-${i}`);
    let callIdx = 0;
    const fetch = vi.fn().mockImplementation(async () => {
      // Each batch returns a disjoint slice of channels; we use the
      // call index to emit a different keyspace per batch so the merge
      // can be validated.
      const slice = ids.slice(callIdx * 1000, (callIdx + 1) * 1000);
      callIdx++;
      const data: Record<string, unknown[]> = {};
      for (const id of slice) data[id] = [];
      return {
        ok: true,
        status: 200,
        headers: new Headers({ "Content-Type": "application/json" }),
        json: async () => ({ data }),
      };
    });
    vi.stubGlobal("fetch", fetch);

    const result = await client.getBulkSchedule(ids, "desde", "hasta");

    // 2500 ids → 3 batches (1000, 1000, 500). All channels present.
    expect(fetch).toHaveBeenCalledTimes(3);
    expect(Object.keys(result)).toHaveLength(2500);
    expect(result["c-0"]).toEqual([]);
    expect(result["c-2499"]).toEqual([]);

    // Verify the request bodies are properly disjoint slices.
    const bodies = fetch.mock.calls.map((c) =>
      JSON.parse((c[1] as RequestInit).body as string),
    );
    expect(bodies[0].channels).toHaveLength(1000);
    expect(bodies[1].channels).toHaveLength(1000);
    expect(bodies[2].channels).toHaveLength(500);
    expect(bodies[0].channels[0]).toBe("c-0");
    expect(bodies[2].channels[499]).toBe("c-2499");
  });
});

// Causa raíz del "no salen las pistas de audio/subtítulos" (reporte de
// usuario 2026-06-10): el backend emite stream_type/stream_index y
// omite los campos vacíos, pero todos los consumers del player hablan
// type/index con nulls. getItem debe normalizar en la frontera.
describe("ApiClient — normalización de media_streams", () => {
  it("getItem convierte la forma del wire al tipo del cliente", async () => {
    const wireItem = {
      id: "it-1",
      type: "movie",
      title: "The Batman",
      media_streams: [
        { stream_index: 0, stream_type: "video", codec: "h264", is_default: true, width: 1920, height: 800, profile: "High" },
        { stream_index: 1, stream_type: "audio", codec: "eac3", is_default: true, channels: 6, language: "spa" },
        // SUBRIP sin language/title omitidos parcialmente, como hace el backend.
        { stream_index: 2, stream_type: "subtitle", codec: "subrip", is_default: false, language: "spa", title: "Castellano Forzados" },
        { stream_index: 3, stream_type: "subtitle", codec: "subrip", is_default: false },
      ],
    };
    vi.stubGlobal("fetch", mockFetch({ data: wireItem }));
    const client = createApiClient("http://test/api/v1");

    const item = await client.getItem("it-1");
    const subs = item.media_streams.filter((s) => s.type === "subtitle");

    expect(subs).toHaveLength(2);
    expect(subs[0]).toMatchObject({
      index: 2,
      type: "subtitle",
      codec: "subrip",
      language: "spa",
      title: "Castellano Forzados",
    });
    // Campos omitidos por el wire → null explícito, no undefined.
    expect(subs[1].language).toBeNull();
    expect(subs[1].title).toBeNull();
    expect(subs[1].index).toBe(3);
    // Los extras del wire (profile, width…) sobreviven para la vista
    // de información del fichero.
    const video = item.media_streams.find((s) => s.type === "video")!;
    expect((video as unknown as Record<string, unknown>).profile).toBe("High");
    expect(item.media_streams.find((s) => s.type === "audio")!.channels).toBe(6);
  });
});

describe("ApiClient — fallos de la revisión", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    document.cookie = "hubplay_csrf=tok123";
  });

  // El reintento tras refrescar el token convertía el FormData a JSON
  // ("{}") y la subida llegaba vacía.
  it("reintenta una subida FormData tras 401 con el mismo FormData", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce({ ok: false, status: 401, json: () => Promise.resolve({}) })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ data: { access_token: "a", refresh_token: "r" } }),
      })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ data: { avatar_image_url: "/x.png" } }),
      });
    vi.stubGlobal("fetch", fetch);
    const client = createApiClient("http://test/api/v1");

    await client.uploadMyAvatar(new File(["x"], "a.png"));

    expect(fetch.mock.calls[2][1].body).toBeInstanceOf(FormData);
  });

  // Un PIN o una clave actual errónea dan 401 INVALID_CREDENTIALS: no es
  // la sesión caducada y no debe refrescar ni echar al usuario.
  it("PIN erróneo: devuelve el error sin refrescar ni cerrar sesión", async () => {
    const fetch = vi.fn().mockResolvedValue({
      ok: false,
      status: 401,
      json: () =>
        Promise.resolve({ error: { code: "INVALID_CREDENTIALS", message: "invalid username or password" } }),
    });
    vi.stubGlobal("fetch", fetch);
    const client = createApiClient("http://test/api/v1");
    const onAuthFailure = vi.fn();
    client.setAuthListener({ onAuthFailure });

    await expect(client.switchProfile("p1", "0000")).rejects.toMatchObject({
      status: 401,
      code: "INVALID_CREDENTIALS",
    });
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(onAuthFailure).not.toHaveBeenCalled();
  });

  // Tras refrescar bien, un 4xx del reintento es el error real de la
  // petición (404, 409...), no un fallo de sesión.
  it("tras refrescar, un 404 del reintento no cierra sesión", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce({ ok: false, status: 401, json: () => Promise.resolve({}) })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ data: { access_token: "a", refresh_token: "r" } }),
      })
      .mockResolvedValueOnce({
        ok: false,
        status: 404,
        json: () => Promise.resolve({ error: { code: "NOT_FOUND", message: "nope" } }),
      });
    vi.stubGlobal("fetch", fetch);
    const client = createApiClient("http://test/api/v1");
    const onAuthFailure = vi.fn();
    client.setAuthListener({ onAuthFailure });

    await expect(client.getHealth()).rejects.toMatchObject({ status: 404, code: "NOT_FOUND" });
    expect(onAuthFailure).not.toHaveBeenCalled();
  });

  // Sin cabecera CSRF el servidor rechaza con 403 cualquier POST con
  // sesión, y la ruta ignoraba la base del cliente.
  it("migrateDatabase manda CSRF y usa la base del cliente", async () => {
    const fetch = vi.fn().mockResolvedValue({ ok: true, status: 200 });
    vi.stubGlobal("fetch", fetch);
    const client = createApiClient("http://test/api/v1");

    await client.migrateDatabase({});

    const [url, init] = fetch.mock.calls[0];
    expect(url).toBe("http://test/api/v1/admin/system/db/migrate");
    expect(init.headers["X-CSRF-Token"]).toBe("tok123");
  });
});

// `unread_count` va fuera de `data`: al sacar solo `data` se perdía, la
// campana no salía nunca y la página de avisos siempre estaba vacía.
it("listMyNotifications conserva los avisos y cuántos hay sin leer", async () => {
  const body = { data: [{ id: "n1", title: "Hola" }], unread_count: 1 };
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, status: 200, json: () => Promise.resolve(body) }));
  await expect(createApiClient("http://test/api/v1").listMyNotifications()).resolves.toEqual(body);
});

// Al dividir el cliente, las query strings escritas a mano pasaron a
// `params`; estas URLs deben ser las mismas que antes.
describe("createApiClient — URLs", () => {
  it.each([
    ["scanLibrary", (c: ReturnType<typeof createApiClient>) => c.scanLibrary("L", true), "/libraries/L/scan?refresh_metadata=true"],
    ["scanLibrary sin refresh", (c: ReturnType<typeof createApiClient>) => c.scanLibrary("L"), "/libraries/L/scan"],
    ["deleteUploadEntry", (c: ReturnType<typeof createApiClient>) => c.deleteUploadEntry("L", "a/b", true), "/libraries/L/files?path=a%2Fb&recursive=true"],
    ["browseUploadFolders raíz", (c: ReturnType<typeof createApiClient>) => c.browseUploadFolders("L", ""), "/libraries/L/upload-browse"],
    ["queryAuditLog", (c: ReturnType<typeof createApiClient>) => c.queryAuditLog({ type: "", actor: "u", limit: 0 }), "/admin/system/audit-log?actor=u"],
    ["leaveChannelStream", (c: ReturnType<typeof createApiClient>) => c.leaveChannelStream("C", "v1"), "/channels/C/hls/viewer?v=v1"],
    ["deleteCorsOrigin", (c: ReturnType<typeof createApiClient>) => c.deleteCorsOrigin("https://a.b"), "/admin/system/cors-origins?origin=https%3A%2F%2Fa.b"],
  ])("%s", async (_name, call, path) => {
    const fetch = vi.fn().mockResolvedValue({ ok: true, status: 204 });
    vi.stubGlobal("fetch", fetch);
    await call(createApiClient("http://test/api/v1"));
    expect(fetch.mock.calls[0][0]).toBe(`http://test/api/v1${path}`);
  });
});
