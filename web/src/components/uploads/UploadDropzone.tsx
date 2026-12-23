import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Upload as UploadIcon, X, FileVideo } from "lucide-react";
import { FolderBrowser } from "./FolderBrowser";
import { api } from "@/api/client";
import type { Library } from "@/api/types";
import { Button, EmptyState } from "@/components/common";
import { useCan } from "@/hooks/useCan";
import { formatBytes } from "@/utils/formatBytes";
import { ACCEPTED_EXTENSIONS, ACCEPTED_EXTENSIONS_SET } from "./acceptedExtensions";
import { type CollisionItem, CollisionModal } from "./CollisionModal";

interface DropzoneProps {
  libraries: Library[];
  quotaUsed?: number;
  /** Sin él no hay tope (propietario). */
  quotaTotal?: number;
  onUpload: (file: File, libraryID: string, subpath: string, overwrite?: boolean) => void;
}

export function UploadDropzone({
  libraries,
  quotaUsed,
  quotaTotal,
  onUpload,
}: DropzoneProps) {
  const { t } = useTranslation();
  const canManageFiles = useCan("can_manage_libraries");
  const [dragging, setDragging] = useState(false);
  const [files, setFiles] = useState<File[]>([]);
  const [libraryID, setLibraryID] = useState<string>(
    libraries[0]?.id ?? "",
  );
  // Subpath dentro de la librería elegida (PR6 file explorer). Vacío
  // = raíz. El FolderBrowser lo actualiza cuando el usuario navega.
  const [subpath, setSubpath] = useState<string>("");
  const [rejectReason, setRejectReason] = useState<string | null>(null);

  // Modal de colisión: cuando el operador suelta ficheros que ya
  // existen en el destino, pausa los uploads y pregunta una decisión
  // por fichero antes de continuar.
  const [collisions, setCollisions] = useState<CollisionItem[] | null>(null);

  // detectCollisions consulta los ficheros existentes del subpath
  // destino y devuelve los nombres que ya están. Lo invocamos en
  // mismo momento que el upload se va a iniciar — TanStack Query
  // cachea la respuesta del browse, así que typically no genera
  // red extra. Si el query NO está cacheado (caso edge), hacemos
  // un fetch via api.browseUploadFolders directo.
  async function detectCollisions(
    libID: string,
    sub: string,
    candidates: File[],
  ): Promise<File[]> {
    if (!libID) return [];
    try {
      const data = await api.browseUploadFolders(libID, sub);
      const existing = new Set((data.files ?? []).map((f) => f.name));
      return candidates.filter((f) => existing.has(f.name));
    } catch {
      // Si el browse falla, asumimos "no hay colisión conocida" y
      // dejamos que el backend resuelva (con sufijo -NNN). Mejor un
      // upload que aterriza con sufijo que bloquear la operación
      // entera por un fallo de red transitorio del browse.
      return [];
    }
  }

  // Mantén el library seleccionado coherente con la lista (puede
  // cambiar si el admin crea/borra librerías mientras la página está
  // abierta).  Patrón "derive state with previous tracking" — la regla
  // react-hooks/set-state-in-effect prohíbe useEffect + setState.
  const libsKey = libraries.map((l) => l.id).join(",");
  const [prevLibsKey, setPrevLibsKey] = useState(libsKey);
  if (prevLibsKey !== libsKey) {
    setPrevLibsKey(libsKey);
    if (!libraryID || !libraries.find((l) => l.id === libraryID)) {
      setLibraryID(libraries[0]?.id ?? "");
    }
  }

  // validateFiles aplica las dos reglas cliente-side (extensión +
  // cuota) y devuelve la slice de aceptados.  Side-effect: pone
  // rejectReason si alguno falla — el caller decide si seguir.
  // Separado de validateAndStage para poder reutilizarlo desde el
  // drop-on-folder (que valida y sube DIRECTO, sin pasar por la cola).
  function validateFiles(incoming: FileList | File[]): File[] {
    setRejectReason(null);
    const arr = Array.from(incoming);
    const valid: File[] = [];
    for (const f of arr) {
      const dot = f.name.lastIndexOf(".");
      const ext = dot >= 0 ? f.name.slice(dot).toLowerCase() : "";
      if (!ACCEPTED_EXTENSIONS_SET.has(ext)) {
        setRejectReason(
          t("uploads.rejectExtension", { name: f.name, ext: ext || "—" }),
        );
        continue;
      }
      if (quotaTotal !== undefined) {
        const headroom = quotaTotal - (quotaUsed ?? 0);
        if (f.size > headroom) {
          setRejectReason(t("uploads.rejectQuota", { name: f.name }));
          continue;
        }
      }
      valid.push(f);
    }
    return valid;
  }

  function validateAndStage(incoming: FileList | File[]) {
    const valid = validateFiles(incoming);
    setFiles((prev) => [...prev, ...valid]);
  }

  // launchOrCollide es el camino común a TODOS los uploads (drop
  // dropzone, drop-on-folder, click "Subir N").  Detecta colisiones
  // con los ficheros existentes en el destino y, si las hay, abre
  // el modal. Sin colisiones inicia directo. Los ficheros sin
  // colisión se lanzan inmediatamente; los conflictivos esperan
  // la decisión del modal.
  async function launchOrCollide(filesToUpload: File[], libID: string, sub: string) {
    if (filesToUpload.length === 0 || !libID) return;
    const colliding = await detectCollisions(libID, sub, filesToUpload);
    const collidingSet = new Set(colliding.map((f) => f.name));

    // Lanza inmediatamente los que NO chocan.
    for (const f of filesToUpload) {
      if (!collidingSet.has(f.name)) {
        onUpload(f, libID, sub, false);
      }
    }

    // Para los que chocan, abre el modal de decisión por fichero.
    if (colliding.length > 0) {
      setCollisions(
        colliding.map((f) => ({
          file: f,
          libraryID: libID,
          subpath: sub,
          existingName: f.name,
          decision: "rename",
        })),
      );
    }
  }

  // resolveCollisions aplica las decisiones del modal y lanza los
  // uploads correspondientes. Llamada al confirmar el modal.
  function resolveCollisions(items: CollisionItem[]) {
    for (const it of items) {
      if (it.decision === "skip") continue;
      onUpload(it.file, it.libraryID, it.subpath, it.decision === "overwrite");
    }
    setCollisions(null);
  }

  // Drop directo sobre una carpeta del FolderBrowser (Termius-style):
  // los ficheros válidos se suben INMEDIATAMENTE a esa carpeta sin
  // pasar por la cola visible. El subpath puede ser distinto del
  // path actual del browser (si arrastras a "Drama" estando en
  // "Movies/", aterriza en "Drama" directo). Si algún fichero falla
  // la validación, los demás suben igual y el rejectReason se ve.
  function handleDropOnFolder(incoming: File[], targetSubpath: string) {
    if (!libraryID) return;
    const valid = validateFiles(incoming);
    void launchOrCollide(valid, libraryID, targetSubpath);
  }

  function onDrop(e: React.DragEvent<HTMLDivElement>) {
    e.preventDefault();
    setDragging(false);
    if (e.dataTransfer.files?.length) {
      validateAndStage(e.dataTransfer.files);
    }
  }

  function onPickerChange(e: React.ChangeEvent<HTMLInputElement>) {
    if (e.target.files?.length) {
      validateAndStage(e.target.files);
    }
    // Permite seleccionar el mismo fichero de nuevo tras retirarlo de
    // la cola: reset del input.
    e.target.value = "";
  }

  function removeFromQueue(index: number) {
    setFiles((prev) => prev.filter((_, i) => i !== index));
  }

  function startAll() {
    if (!libraryID) return;
    void launchOrCollide(files, libraryID, subpath);
    setFiles([]);
  }

  if (libraries.length === 0) {
    return (
      <EmptyState
        title={t("uploads.noLibrariesTitle")}
        description={t("uploads.noLibrariesDesc")}
      />
    );
  }

  return (
    <section className="flex flex-col gap-3">
      <div
        onDragOver={(e) => {
          e.preventDefault();
          setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={onDrop}
        className={[
          "flex flex-col items-center justify-center gap-3 rounded-(--radius-lg) border-2 border-dashed p-8 transition-colors text-center",
          dragging
            ? "border-accent bg-accent/10"
            : "border-border bg-bg-elevated",
        ].join(" ")}
      >
        <UploadIcon size={32} className="text-text-muted" aria-hidden />
        <p className="text-sm text-text-secondary">
          {t("uploads.dropzoneHint")}
        </p>
        <label className="cursor-pointer text-sm font-medium text-accent hover:underline">
          {t("uploads.pickerCta")}
          <input
            type="file"
            multiple
            className="hidden"
            accept={ACCEPTED_EXTENSIONS.join(",")}
            onChange={onPickerChange}
          />
        </label>
        <p className="text-xs text-text-muted/70">
          {t("uploads.dropzoneSecondaryHint", {
            defaultValue:
              "O arrastra los ficheros directamente sobre una carpeta del explorador de abajo para subir ahí.",
          })}
        </p>
      </div>

      {rejectReason && (
        <p className="text-sm text-red-400" role="alert">
          {rejectReason}
        </p>
      )}

      {/* Folder browser SIEMPRE visible — el drop-on-folder es el
          flujo principal Termius-style, no requiere encolar antes.
          La cola visible aparece SOLO si el usuario suelta en el
          dropzone general (que stage en lugar de subir directo). */}
      <FolderBrowser
        libraries={libraries}
        libraryID={libraryID}
        path={subpath}
        onChange={(libID, p) => {
          setLibraryID(libID);
          setSubpath(p);
        }}
        onDropFiles={handleDropOnFolder}
        canManageFiles={canManageFiles}
      />

      {files.length > 0 && (
        <div className="flex flex-col gap-3 rounded-(--radius-md) border border-border bg-bg-elevated p-4">
          <ul className="flex flex-col gap-1">
            {files.map((f, i) => (
              // name+size+lastModified hace la key única por fichero
              // sin depender del índice (varios ficheros con mismo
              // nombre pero distinto tamaño no colisionan). El índice
              // sigue haciendo falta para removeFromQueue().
              <li
                key={`${f.name}-${f.size}-${f.lastModified}`}
                className="flex items-center justify-between gap-3 text-sm"
              >
                <span className="flex items-center gap-2 truncate">
                  <FileVideo size={14} className="text-text-muted shrink-0" aria-hidden />
                  <span className="truncate">{f.name}</span>
                  <span className="text-text-muted shrink-0">
                    {formatBytes(f.size)}
                  </span>
                </span>
                <button
                  type="button"
                  onClick={() => removeFromQueue(i)}
                  aria-label={t("common.remove", { defaultValue: "Eliminar" })}
                  className="text-text-muted hover:text-text-primary"
                >
                  <X size={14} aria-hidden />
                </button>
              </li>
            ))}
          </ul>

          <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
            <span className="text-text-muted">
              {subpath ? (
                <>
                  {t("uploads.targetHere", { defaultValue: "Subir a" })}{" "}
                  <span className="font-mono text-text-secondary">/{subpath}</span>
                </>
              ) : (
                t("uploads.targetRoot", {
                  defaultValue: "Subir a la raíz de la biblioteca",
                })
              )}
            </span>
            <Button onClick={startAll} disabled={!libraryID || files.length === 0}>
              {t("uploads.startCta", { count: files.length })}
            </Button>
          </div>
        </div>
      )}

      {collisions && (
        <CollisionModal
          items={collisions}
          canOverwrite={canManageFiles}
          onCancel={() => setCollisions(null)}
          onConfirm={resolveCollisions}
        />
      )}

      {quotaTotal !== undefined && (
        <p className="text-xs text-text-muted">
          {t("uploads.quotaLine", {
            used: formatBytes(quotaUsed ?? 0),
            total: formatBytes(quotaTotal),
          })}
        </p>
      )}
    </section>
  );
}

// ─── ActiveUploadRow ─────────────────────────────────────────────────
