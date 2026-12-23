// Página /uploads — frontend de la feature PR2 (subida de media).
//
// Layout:
//   ┌────────────────────────────────────────────────────────────────┐
//   │ Drop zone + library picker                                     │
//   │  · drag & drop o file picker                                   │
//   │  · selector de librería destino (movies/shows del usuario)     │
//   │  · botón "Subir" inicia tus-js                                 │
//   ├────────────────────────────────────────────────────────────────┤
//   │ Activos — lista de uploads en vuelo                            │
//   │  · barra de progreso 0..100% durante bytes                     │
//   │  · phase label tras 100% (validating/probing/moving/indexing)  │
//   │  · botón cancelar                                              │
//   ├────────────────────────────────────────────────────────────────┤
//   │ Historial — audit log del usuario (últimos 50)                 │
//   │  · accepted, rejected, aborted, error                          │
//   │  · final_path + mime + duración + bytes                        │
//   └────────────────────────────────────────────────────────────────┘
//
// State machine de cada ActiveUpload:
//
//   queued (file en cola, sin POST aún)
//     │
//     ▼  user clicks Subir → tus-js POST de creación
//   uploading (progress 0..1 desde tus-js onProgress)
//     │
//     ▼  100% bytes enviados, tusd dispara CompleteUploads → service.Finish
//   validating → probing → moving → indexing
//     │  (todas vía SSE upload.phase, server-pushed)
//     ▼
//   done (SSE upload.done) | error (SSE upload.error / abort cliente)
//
// Cuando done/error: el upload "se gradúa" — se quita del panel
// Activos y se invalida la query del Historial para que aparezca.

import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import * as tus from "tus-js-client";
import { api } from "@/api/client";
import { getCookie } from "@/api/http";
import { tusAuthRetry } from "@/api/tusAuth";
import {
  useMe,
  useLibraries,
  useMyUploads,
  useUploadEvents,
  type ActiveUpload,
  type UploadEvent,
  phaseToStatus,
} from "@/api/hooks";
import { queryKeys } from "@/api/queryKeys";
import { EmptyState, PageHeader } from "@/components/common";
import { UploadDropzone } from "@/components/uploads/UploadDropzone";
import { ActiveUploadRow, UploadHistoryList } from "@/components/uploads/UploadLists";

export default function Uploads() {
  const { t } = useTranslation();
  const { data: me } = useMe();
  const { data: libraries } = useLibraries();
  const { data: history = [] } = useMyUploads(50, !!me?.can_upload);
  const queryClient = useQueryClient();

  const [active, setActive] = useState<ActiveUpload[]>([]);

  // Librerías elegibles: tipos movies/shows a los que el usuario tiene
  // acceso. Las libtv / sin paths quedan fuera (el backend rechazaría
  // igualmente). La lista la usa el picker; si está vacía, el dropzone
  // muestra empty-state.
  const targetableLibraries = useMemo(
    () =>
      (libraries ?? []).filter(
        (lib) => lib.content_type === "movies" || lib.content_type === "shows",
      ),
    [libraries],
  );

  // SSE handler: traduce events a mutaciones del array de activos.
  // El correlacionador es serverID (asignado al obtener Location del
  // POST tus). Si llega un evento con id desconocido lo ignoramos
  // silencioso — puede ser un upload de otra pestaña del mismo
  // usuario (el filtro por user_id ya lo hace el server, pero
  // pestañas distintas no comparten state).
  const onUploadEvent = useCallback(
    (evt: UploadEvent) => {
      setActive((prev) => {
        const idx = prev.findIndex((u) => u.serverID === evt.data.id);
        if (idx < 0) return prev;
        const next = [...prev];
        const cur = { ...next[idx] };
        if (evt.type === "upload.phase" && evt.data.phase) {
          cur.status = phaseToStatus(evt.data.phase);
        } else if (evt.type === "upload.done") {
          cur.status = "done";
        } else if (evt.type === "upload.error") {
          cur.status = "error";
          cur.errorMessage = evt.data.reason ?? "";
        }
        next[idx] = cur;
        return next;
      });
      // Terminal events: invalida historial para que aparezca la fila
      // y arranca un timer para limpiar el upload del panel Activos.
      if (evt.type === "upload.done" || evt.type === "upload.error") {
        queryClient.invalidateQueries({ queryKey: ["uploads"] });
        queryClient.invalidateQueries({ queryKey: queryKeys.me }); // espacio usado
        // Mantenemos el item en el panel 3s para que el usuario vea
        // el estado final antes de que desaparezca.
        const targetID = evt.data.id;
        setTimeout(() => {
          setActive((prev) => prev.filter((u) => u.serverID !== targetID));
        }, 3000);
      }
    },
    [queryClient],
  );

  useUploadEvents(onUploadEvent, !!me?.can_upload);

  // Cleanup en unmount: abortar uploads activos para no dejar bytes
  // huérfanos en el staging. La pipeline.Aborted del server libera
  // la cuota y borra el blob.
  //
  // Patrón "latest value via ref": el unmount cleanup necesita leer
  // el estado actualizado de `active`. Añadirlo a deps re-ejecutaría
  // el cleanup en cada cambio (abortando uploads activos cada vez
  // que cambian estado). El ref se actualiza en un effect dedicado
  // y el cleanup lee `.current` al disparar, garantizando snapshot
  // fresco — todo dentro de effects, satisfaciendo react-hooks/refs.
  const activeRef = useRef(active);
  useEffect(() => {
    activeRef.current = active;
  }, [active]);
  useEffect(() => {
    return () => {
      for (const u of activeRef.current) {
        if (u.tusUpload && (u.status === "uploading" || u.status === "queued")) {
          // Limpieza best-effort.
          u.tusUpload.abort(true).catch(() => {});
        }
      }
    };
  }, []);

  function startUpload(file: File, libraryID: string, subpath: string, overwrite: boolean = false) {
    const localID = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const initial: ActiveUpload = {
      localID,
      serverID: null,
      filename: file.name,
      size: file.size,
      libraryID,
      status: "queued",
      progress: 0,
    };
    setActive((prev) => [...prev, initial]);

    // CSRF token. El middleware CSRFProtect del backend rechaza
    // cualquier mutación con cookie auth si NO trae X-CSRF-Token con
    // el valor del cookie hubplay_csrf — defensa contra CSRF
    // cross-origin que un atacante podría dispararar via un <form>
    // o fetch hostil.  tus-js-client no sabe del CSRF, así que se lo
    // pasamos en `headers` y lo añade a TODAS las peticiones
    // (POST creación, PATCH chunks, HEAD, DELETE).
    const csrfToken = getCookie("hubplay_csrf");

    const upload = new tus.Upload(file, {
      endpoint: api.uploadsEndpoint(),
      headers: csrfToken ? { "X-CSRF-Token": csrfToken } : {},
      // Auth via cookie hubplay_access — los XHR de tus-js-client
      // envían cookies automáticamente en same-origin (caso producción:
      // el SPA y el API viven en el mismo binario Go). Para deploys
      // tras proxy con CORS habría que añadir un onBeforeRequest que
      // ponga `req.setRequestCredentials("include")`; cuando llegue
      // ese deploy lo cableamos.
      //
      // chunkSize 8 MiB es el sweet spot: el server escribe en buffer
      // interno de 1 MiB, chunks demasiado grandes ocupan memoria,
      // demasiado pequeños hacen muchas PATCH requests.
      chunkSize: 8 * 1024 * 1024,
      // retryDelays opt-in: tus reintenta automáticamente cuando la
      // red parpadea, lo cual es exactamente lo que queremos para un
      // upload grande sobre una conexión casera.
      retryDelays: [0, 1000, 3000, 5000, 10000],
      // Un 401 (token caducado en una subida de más de 15 min) refresca
      // y reintenta en vez de abortar.
      ...tusAuthRetry(api.refresh),
      metadata: {
        filename: file.name,
        filetype: file.type || "application/octet-stream",
        library_id: libraryID,
        // Subpath dentro de la librería (PR6 file explorer). Vacío =
        // raíz, mismo comportamiento pre-PR6. tusd lo persiste en su
        // .info y el pipeline post-bytes lo lee desde ahí.
        subpath: subpath,
        // Overwrite: marca explícita del modal de colisión. Sin esta
        // metadata el pipeline añade sufijo -NNN ante choque; con
        // "true" pisa. tus persiste strings, así que el backend lee
        // overwrite=="true".
        overwrite: overwrite ? "true" : "",
      },
      onError: (err) => {
        setActive((prev) =>
          prev.map((u) =>
            u.localID === localID
              ? { ...u, status: "error", errorMessage: err.message }
              : u,
          ),
        );
      },
      onProgress: (bytesSent, bytesTotal) => {
        const pct = bytesTotal > 0 ? bytesSent / bytesTotal : 0;
        setActive((prev) =>
          prev.map((u) =>
            u.localID === localID
              ? { ...u, status: "uploading", progress: pct }
              : u,
          ),
        );
      },
      onAfterResponse: (req, res) => {
        // tras el POST de creación, tus expone upload.url; capturamos
        // el id (último segmento) para correlacionar SSE.
        if (req.getMethod() === "POST" && res.getStatus() === 201) {
          const loc = res.getHeader("Location") ?? "";
          // Location: /api/v1/uploads/<id>
          const id = loc.split("/").filter(Boolean).pop() ?? null;
          setActive((prev) =>
            prev.map((u) =>
              u.localID === localID ? { ...u, serverID: id } : u,
            ),
          );
        }
      },
      onSuccess: () => {
        // No marcamos done aquí — la fase final llega vía SSE cuando
        // la pipeline del backend termina. tus.onSuccess sólo dice
        // "los bytes están en disco del server"; queda validate/probe/
        // move/index por hacer.
      },
    });

    setActive((prev) =>
      prev.map((u) => (u.localID === localID ? { ...u, tusUpload: upload } : u)),
    );
    upload.start();
  }

  function cancelUpload(localID: string) {
    setActive((prev) => {
      const u = prev.find((x) => x.localID === localID);
      if (u?.tusUpload) {
        u.tusUpload.abort(true).catch(() => {});
      }
      return prev.filter((x) => x.localID !== localID);
    });
  }

  if (!me) return null;
  if (!me.can_upload) {
    return (
      <div className="px-4 py-8 sm:px-10">
        <EmptyState
          title={t("uploads.notAllowedTitle")}
          description={t("uploads.notAllowedDesc")}
        />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-6 px-4 py-6 sm:px-10 sm:py-8">
      <PageHeader title={t("uploads.title")} subtitle={t("uploads.subtitle")} />

      <UploadDropzone
        libraries={targetableLibraries}
        quotaUsed={me.upload_used_bytes}
        quotaTotal={me.is_owner ? undefined : (me.upload_quota_bytes ?? 0)}
        onUpload={startUpload}
      />

      {active.length > 0 && (
        <section className="flex flex-col gap-3">
          <h2 className="text-base font-semibold text-text-primary">
            {t("uploads.activeTitle")}
          </h2>
          <ul className="flex flex-col gap-2">
            {active.map((u) => (
              <ActiveUploadRow
                key={u.localID}
                upload={u}
                onCancel={() => cancelUpload(u.localID)}
              />
            ))}
          </ul>
        </section>
      )}

      <section className="flex flex-col gap-3">
        <h2 className="text-base font-semibold text-text-primary">
          {t("uploads.historyTitle")}
        </h2>
        <UploadHistoryList entries={history} />
      </section>
    </div>
  );
}

// ─── UploadDropzone ──────────────────────────────────────────────────
