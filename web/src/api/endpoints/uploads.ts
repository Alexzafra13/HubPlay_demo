import type { UploadAuditEntry, UploadBrowseResponse } from "../types";
import type { Http } from "../http";

/** Subidas (tus) y explorador de ficheros de una biblioteca. */
export function uploadsApi(h: Http) {
  const lib = (id: string, rest: string) => `/libraries/${id}${rest}`;

  return {
    /** Subidas del propio usuario; las nuevas llegan por SSE. */
    listMyUploads: (limit = 50) => h.get<UploadAuditEntry[]>("/uploads/mine", { limit }),

    // La barra final importa: tusd compone Location como <base><id>.
    uploadsEndpoint: () => h.url("/uploads/"),

    /** `path` relativo a la biblioteca; vacío = raíz. */
    browseUploadFolders: (libraryID: string, path: string) =>
      h.get<UploadBrowseResponse>(lib(libraryID, "/upload-browse"), { path: path || undefined }),

    /** Idempotente: si existe devuelve 201 igual. */
    createUploadFolder: (libraryID: string, path: string) => h.post(lib(libraryID, "/folders"), { path }),

    /** Una carpeta con contenido exige `recursive` (si no, 409). */
    deleteUploadEntry: (libraryID: string, path: string, recursive: boolean) =>
      h.del(lib(libraryID, "/files"), { params: { path, recursive: recursive ? "true" : undefined } }),

    /** Falla si `to` ya existe. */
    renameUploadEntry: (libraryID: string, from: string, to: string) =>
      h.post(lib(libraryID, "/files/rename"), { from, to }),
  };
}
