package db

import (
	"context"
	"fmt"

	"hubplay/internal/domain"
)

// SetUpload guarda el permiso de subir y el tope de bytes. SQL a mano: sqlc
// 1.31 trunca estos UPDATE (ver ListProfilesForOwner).
func (r *UserRepository) SetUpload(ctx context.Context, id string, canUpload bool, quotaBytes int64) error {
	query := rewritePlaceholders(r.driver(), `UPDATE users SET can_upload = ?, upload_quota_bytes = ? WHERE id = ?`)
	if _, err := r.db.ExecContext(ctx, query, canUpload, quotaBytes, id); err != nil {
		return fmt.Errorf("set upload: %w", err)
	}
	return nil
}

func (r *UserRepository) driver() string {
	if r.useSQLite() {
		return DriverSQLite
	}
	return DriverPostgres
}

// ReserveUploadBytes suma `delta` al espacio usado si el usuario puede subir y
// le cabe; el propietario, siempre: el disco es suyo. Si no,
// domain.ErrUploadQuotaExceeded. Todo va en el WHERE para que dos subidas a
// la vez no se cuelen juntas. Si la subida no llega a entrar hay que
// devolverlo con ReleaseUploadBytes.
func (r *UserRepository) ReserveUploadBytes(ctx context.Context, id string, delta int64) error {
	query := rewritePlaceholders(r.driver(), `UPDATE users
		SET upload_used_bytes = upload_used_bytes + ?
		WHERE id = ?
		  AND (is_owner = TRUE
		       OR (can_upload = TRUE AND upload_used_bytes + ? <= upload_quota_bytes))`)
	res, err := r.db.ExecContext(ctx, query, delta, id, delta)
	if err != nil {
		return fmt.Errorf("reserve upload bytes: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("reserve upload bytes (rows affected): %w", err)
	}
	if rows == 0 {
		// Sentinel sin envoltorio rico para que callers que solo
		// quieren distinguir quota-exceeded de errores reales
		// funcionen con errors.Is.
		return domain.ErrUploadQuotaExceeded
	}
	return nil
}

// ReleaseUploadBytes decrementa la contabilidad cuando un upload se
// cancela, falla la validación post-bytes, o se borra. El cap a 0
// vive en la query (MAX en SQLite, GREATEST en Postgres) para que
// sea robusto frente a llamadas duplicadas o un drift contable.
func (r *UserRepository) ReleaseUploadBytes(ctx context.Context, id string, delta int64) error {
	if delta <= 0 {
		return nil // no-op: liberar 0 o negativo es contrato silencioso
	}
	var query string
	if r.useSQLite() {
		query = `UPDATE users SET upload_used_bytes = MAX(upload_used_bytes - ?, 0) WHERE id = ?`
	} else {
		query = rewritePlaceholders(DriverPostgres,
			`UPDATE users SET upload_used_bytes = GREATEST(upload_used_bytes - ?, 0) WHERE id = ?`)
	}
	if _, err := r.db.ExecContext(ctx, query, delta, id); err != nil {
		return fmt.Errorf("release upload bytes: %w", err)
	}
	return nil
}
