import { describe, it, expect, vi } from "vitest";
import * as tus from "tus-js-client";
import type { HttpRequest, HttpResponse, HttpStack } from "tus-js-client";
import { tusAuthRetry } from "./tusAuth";

// Pila HTTP falsa: crea la subida y la primera PATCH devuelve 401 (token
// caducado); tras refrescar, la PATCH entra.
function fakeStack(isRefreshed: () => boolean): HttpStack & { patches: number } {
  const stack = {
    patches: 0,
    getName: () => "fake",
    createRequest(method: string, url: string): HttpRequest {
      const headers: Record<string, string> = {};
      return {
        getMethod: () => method,
        getURL: () => url,
        setHeader: (k, v) => {
          headers[k] = v;
        },
        getHeader: (k) => headers[k],
        setProgressHandler: () => {},
        abort: () => Promise.resolve(),
        getUnderlyingObject: () => null,
        send: async (): Promise<HttpResponse> => {
          let status = 204;
          const resHeaders: Record<string, string> = {};
          if (method === "POST") {
            status = 201;
            resHeaders.Location = "/api/v1/uploads/abc";
          } else if (method === "HEAD") {
            // Al reintentar, tus pregunta por dónde iba.
            status = 200;
            resHeaders["Upload-Offset"] = "0";
            resHeaders["Upload-Length"] = "3";
          } else if (method === "PATCH") {
            stack.patches++;
            if (!isRefreshed()) status = 401;
            else resHeaders["Upload-Offset"] = "3";
          }
          return {
            getStatus: () => status,
            getHeader: (k) => resHeaders[k],
            getBody: () => "",
            getUnderlyingObject: () => null,
          };
        },
      };
    },
  };
  return stack;
}

function runUpload(extra: Partial<tus.UploadOptions>, stack: HttpStack) {
  return new Promise<"ok" | "error">((resolve) => {
    // Vitest carga la build node de tus, que no acepta Blob.
    const upload = new tus.Upload(Buffer.from("abc"), {
      endpoint: "http://test/api/v1/uploads/",
      httpStack: stack,
      retryDelays: [0, 0, 0],
      storeFingerprintForResuming: false,
      onSuccess: () => resolve("ok"),
      onError: () => resolve("error"),
      ...extra,
    });
    upload.start();
  });
}

describe("tusAuthRetry", () => {
  it("sin el hook, un 401 a mitad de subida la mata (comportamiento de tus)", async () => {
    const stack = fakeStack(() => false);
    expect(await runUpload({}, stack)).toBe("error");
  });

  it("un 401 refresca el token y la subida sigue", async () => {
    let refreshed = false;
    const refresh = vi.fn(async () => {
      refreshed = true;
    });
    const stack = fakeStack(() => refreshed);

    expect(await runUpload(tusAuthRetry(refresh), stack)).toBe("ok");
    expect(refresh).toHaveBeenCalledOnce();
    expect(stack.patches).toBe(2);
  });

  it("si el refresco falla, acaba en error tras agotar los reintentos", async () => {
    const refresh = vi.fn(() => Promise.reject(new Error("expired")));
    const stack = fakeStack(() => false);

    expect(await runUpload(tusAuthRetry(refresh), stack)).toBe("error");
    expect(refresh).toHaveBeenCalledTimes(3);
  });

  it("los demás 4xx no se reintentan", async () => {
    const err = { originalResponse: { getStatus: () => 403 } } as unknown as tus.DetailedError;
    expect(tusAuthRetry(vi.fn()).onShouldRetry!(err, 0, {})).toBe(false);
  });
});
