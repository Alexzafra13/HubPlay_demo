package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/db"
)

// Restaurar no cambia la base de datos en caliente: la copia se deja al lado
// (db.PendingRestoreFilename) y la aplica el siguiente arranque. Con Postgres
// las dos rutas dan 501: para eso están pg_dump y pg_restore.
const maxRestoreUploadBytes = int64(10 * 1024 * 1024 * 1024)

type AdminBackupHandler struct {
	backup db.BackupOperator
	driver string
	dbPath string
	audit  handlers.AuditEmitter
	logger *slog.Logger
}

// NewAdminBackupHandler consume db.BackupOperator (típicamente
// *db.Maintenance) en lugar de `*sql.DB`. Cierra el olor K: el
// handler no debe poder ejecutar SQL arbitrario — sólo VacuumInto
// vía el contrato estrecho. audit nil-safe.
func NewAdminBackupHandler(driver string, backupOp db.BackupOperator, dbPath string, audit handlers.AuditEmitter, logger *slog.Logger) *AdminBackupHandler {
	return &AdminBackupHandler{
		backup: backupOp,
		driver: driver,
		audit:  audit,
		dbPath: dbPath,
		logger: logger,
	}
}

func (h *AdminBackupHandler) auditEmit() handlers.AuditEmitter {
	if h.audit != nil {
		return h.audit
	}
	return handlers.NoopAudit{}
}

// notImplementedForPostgres centralises the response for the two
// admin backup endpoints when the binary is running against Postgres.
// Returns true (and writes the response) when the request should
// stop; false when the active backend supports the operation and
// the caller should proceed.
func (h *AdminBackupHandler) notImplementedForPostgres(w http.ResponseWriter, r *http.Request, op string) bool {
	if h.driver != db.DriverPostgres {
		return false
	}
	handlers.RespondError(w, r, http.StatusNotImplemented, "POSTGRES_BACKUP_NOT_SUPPORTED",
		fmt.Sprintf("%s is not available when the backend is Postgres — use pg_dump / pg_restore against the cluster directly", op))
	return true
}

// Download streams a fresh consistent snapshot of the SQLite
// database to the client as `application/octet-stream`. Filename
// includes a UTC timestamp so multiple downloads in a session don't
// overwrite each other in the operator's Downloads folder.
func (h *AdminBackupHandler) Download(w http.ResponseWriter, r *http.Request) {
	_ = handlers.DisableWriteDeadline(w)
	if h.notImplementedForPostgres(w, r, "Backup download") {
		return
	}
	dir := filepath.Dir(h.dbPath)
	stamp := time.Now().UTC().Format("20060102-150405")
	tmpPath := filepath.Join(dir, fmt.Sprintf(".backup-%s.db", stamp))

	// `VACUUM INTO 'path'` is the SQLite-blessed live backup primitive.
	// Delegamos en db.BackupOperator que envuelve la llamada; ese
	// contrato refuse Postgres (devuelve error) y no expone Exec
	// arbitrario al handler.
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	if err := h.backup.VacuumInto(ctx, tmpPath); err != nil {
		h.logger.Error("backup VACUUM INTO failed", "error", err, "tmp", tmpPath)
		handlers.RespondError(w, r, http.StatusInternalServerError, "BACKUP_FAILED",
			"failed to create backup snapshot")
		return
	}
	defer func() {
		if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			h.logger.Warn("could not remove backup tmp", "path", tmpPath, "error", rmErr)
		}
	}()

	f, err := os.Open(tmpPath)
	if err != nil {
		handlers.RespondError(w, r, http.StatusInternalServerError, "BACKUP_FAILED",
			"failed to read backup snapshot")
		return
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		handlers.RespondError(w, r, http.StatusInternalServerError, "BACKUP_FAILED",
			"failed to stat backup snapshot")
		return
	}

	filename := fmt.Sprintf("hubplay-backup-%s.db", stamp)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", stat.Size()))
	// Audit ANTES de empezar el stream — si el cliente se desconecta
	// a mitad, el log igual queda: alguien autenticado pidió un dump.
	h.auditEmit().LogBackupDownloaded(r.Context(), r)
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, f); err != nil {
		// Connection probably gone; nothing to recover. Log and let
		// the deferred cleanup run.
		h.logger.Warn("backup stream interrupted", "error", err)
	}
}

// Upload guarda la copia subida (campo "backup") para el próximo arranque.
func (h *AdminBackupHandler) Upload(w http.ResponseWriter, r *http.Request) {
	if h.notImplementedForPostgres(w, r, "Backup restore") {
		return
	}
	handlers.AllowSlowUpload(w)
	r.Body = http.MaxBytesReader(w, r.Body, maxRestoreUploadBytes)
	file, err := backupPart(r)
	if err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR",
			"missing 'backup' file in multipart form")
		return
	}

	pendingPath := filepath.Join(filepath.Dir(h.dbPath), db.PendingRestoreFilename)
	tmpPath := pendingPath + ".tmp"
	defer os.Remove(tmpPath) //nolint:errcheck // si todo va bien ya está renombrado

	written, err := saveFile(tmpPath, file)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		handlers.RespondError(w, r, http.StatusRequestEntityTooLarge, "UPLOAD_TOO_LARGE",
			fmt.Sprintf("backup larger than %d bytes", maxRestoreUploadBytes))
		return
	case err != nil:
		h.logger.Error("save uploaded backup", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "RESTORE_FAILED",
			"failed to write upload to staging file")
		return
	}
	// Lo comprueba también el arranque, pero así se entera ahora.
	if err := db.VerifySQLiteHeader(tmpPath); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR",
			"uploaded file does not look like a SQLite database")
		return
	}
	if err := os.Rename(tmpPath, pendingPath); err != nil {
		handlers.RespondError(w, r, http.StatusInternalServerError, "RESTORE_FAILED",
			"failed to stage restore file")
		return
	}

	h.logger.Info("backup staged for restore on next restart",
		"path", pendingPath, "size_bytes", written, "uploaded_filename", file.FileName())
	h.auditEmit().LogBackupRestored(r.Context(), r)

	handlers.RespondData(w, http.StatusOK, map[string]any{
		"staged":            true,
		"size_bytes":        written,
		"uploaded_filename": file.FileName(),
		"applies_on":        "next_restart",
	})
}

// backupPart busca el campo "backup" sin guardar nada: ParseMultipartForm
// escribía antes el fichero entero en /tmp.
func backupPart(r *http.Request) (*multipart.Part, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := parts.NextPart()
		if err != nil || part.FormName() == "backup" {
			return part, err
		}
	}
}

func saveFile(path string, src io.Reader) (int64, error) {
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, src)
	return n, errors.Join(err, out.Close())
}
