package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
)

// ─── Admin permissions (migración 055) ──────────────────────────────
//
// Raw SQL por la misma razón que las mutaciones de upload: sqlc 1.31.1
// trunca queries con whitelists largas + WHERE compuestos como el de
// TransferOwnership. Las superficies son pocas y estables, así que el
// coste de mantenimiento es bajo.

// validPermissionColumn: whitelist de columnas que SetPermission puede
// tocar. Definida aquí (en el repo) para que ningún caller pueda meter
// SQL via el campo `permission` — incluso aunque el handler validara,
// la defensa en profundidad es barata.
var validPermissionColumn = map[string]struct{}{
	"can_manage_admins":    {},
	"can_manage_users":     {},
	"can_manage_libraries": {},
	"can_manage_iptv":      {},
	"can_edit_metadata":    {},
	"can_change_artwork":   {},
	"can_view_audit":       {},
	"can_upload":           {},
}

// SetPermission flipea un flag granular. column DEBE estar en el
// whitelist; cualquier otro valor devuelve error (defense in depth
// — el handler valida también, pero queremos doble candado).
//
// is_owner NO es modificable por esta función — la transferencia va
// por TransferOwnership que es atómica y respeta la unicidad.
func (r *UserRepository) SetPermission(ctx context.Context, id, column string, value bool) error {
	if _, ok := validPermissionColumn[column]; !ok {
		return fmt.Errorf("invalid permission column %q", column)
	}
	driver := DriverSQLite
	if !r.useSQLite() {
		driver = DriverPostgres
	}
	// Safe: column ya pasó el whitelist; no hay inyección posible.
	q := rewritePlaceholders(driver, fmt.Sprintf("UPDATE users SET %s = ? WHERE id = ?", column))
	if _, err := r.db.ExecContext(ctx, q, value, id); err != nil {
		return fmt.Errorf("set permission %s: %w", column, err)
	}
	return nil
}

// GetOwnerID devuelve el id del usuario con is_owner=true. Vacío si
// no hay owner aún (instalación fresca antes del setup wizard).
//
// El owner es INMUTABLE de por vida — quien instala la app y crea la
// primera cuenta es el dueño y no hay UI para transferirlo. Si el
// owner pierde acceso (contraseña perdida, cuenta borrada
// accidentalmente), la recuperación va vía acceso al servidor +
// edición directa de la DB (es self-hosted; el operador tiene
// shell). Decisión consciente para no exponer una vía de "ceder
// instalación" que abre superficie de errores (admin secundario
// comprometido convenciendo al owner de transferir, etc.).
func (r *UserRepository) GetOwnerID(ctx context.Context) (string, error) {
	driver := DriverSQLite
	if !r.useSQLite() {
		driver = DriverPostgres
	}
	q := rewritePlaceholders(driver, `SELECT id FROM users WHERE is_owner = 1 LIMIT 1`)
	if driver == DriverPostgres {
		q = `SELECT id FROM users WHERE is_owner = TRUE LIMIT 1`
	}
	var id string
	err := r.db.QueryRowContext(ctx, q).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get owner id: %w", err)
	}
	return id, nil
}

// EnsureOwner promueve a `userID` como owner SI Y SOLO SI no existe
// owner aún. Idempotente: si ya hay owner (de un backfill previo o
// de otra llamada anterior a esta función), no toca nada. Devuelve
// `promoted=true` cuando la fila se modificó.
//
// La llama el setup wizard tras crear el primer admin de un install
// fresh. La migración 055 sólo promueve al admin más antiguo si la
// tabla ya tenía admins en el momento de aplicarse; en un install
// nuevo la migración corre sobre tabla vacía y nadie acaba con
// is_owner=true. Sin este método, la app fresca quedaría sin owner
// y RequireOwner devolvería 403 en backup, keystore, federation y
// restart — instalación rota.
//
// La operación es atómica: una sola UPDATE con dos condiciones —
//  1. El target debe ser admin cuenta-titular.
//  2. NO debe existir ya un owner en la DB.
//
// El índice parcial UNIQUE WHERE is_owner=1 garantiza que ninguna
// race (dos setups concurrentes en una instalación rara) cree dos
// owners — la segunda UPDATE fallaría con constraint violation.
func (r *UserRepository) EnsureOwner(ctx context.Context, userID string) (bool, error) {
	driver := DriverSQLite
	if !r.useSQLite() {
		driver = DriverPostgres
	}
	trueVal := "1"
	if driver == DriverPostgres {
		trueVal = "TRUE"
	}

	// La condición "no existe owner aún" la metemos como un subselect
	// dentro del WHERE; SQLite y Postgres aceptan NOT EXISTS en UPDATE.
	// Al promover, otorgamos también TODOS los flags granulares para
	// que el owner pueda operar todo sin pasos extra.
	q := rewritePlaceholders(driver, fmt.Sprintf(
		`UPDATE users SET is_owner = %s,
			can_manage_admins = %s,
			can_manage_users = %s,
			can_manage_libraries = %s,
			can_manage_iptv = %s,
			can_edit_metadata = %s,
			can_change_artwork = %s,
			can_view_audit = %s
		WHERE id = ?
		  AND role = 'admin'
		  AND parent_user_id IS NULL
		  AND NOT EXISTS (SELECT 1 FROM users WHERE is_owner = %s)`,
		trueVal, trueVal, trueVal, trueVal, trueVal, trueVal, trueVal, trueVal, trueVal))

	res, err := r.db.ExecContext(ctx, q, userID)
	if err != nil {
		return false, fmt.Errorf("ensure owner: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("ensure owner rows: %w", err)
	}
	return n > 0, nil
}

func (r *UserRepository) SetAccessExpiresAt(ctx context.Context, id string, expiresAt *time.Time) error {
	var nt sql.NullTime
	if expiresAt != nil {
		nt = sql.NullTime{Time: expiresAt.UTC(), Valid: true}
	}
	if r.useSQLite() {
		if err := r.sq.UpdateUserAccessExpiresAt(ctx, sqlc.UpdateUserAccessExpiresAtParams{
			ID:              id,
			AccessExpiresAt: nt,
		}); err != nil {
			return fmt.Errorf("set access expires at: %w", err)
		}
		return nil
	}
	if err := r.pq.UpdateUserAccessExpiresAt(ctx, sqlc_pg.UpdateUserAccessExpiresAtParams{
		ID:              id,
		AccessExpiresAt: nt,
	}); err != nil {
		return fmt.Errorf("set access expires at: %w", err)
	}
	return nil
}

func (r *UserRepository) PrimaryAdminID(ctx context.Context) (string, error) {
	var (
		id  string
		err error
	)
	if r.useSQLite() {
		id, err = r.sq.GetPrimaryAdminID(ctx)
	} else {
		id, err = r.pq.GetPrimaryAdminID(ctx)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("primary admin id: %w", err)
	}
	return id, nil
}

// ListAdminIDs devuelve los IDs de todos los admins activos (role=admin
// y sin parent_user_id, es decir titulares de hogar, no perfiles). Lo
// usa el servicio de notificaciones para hacer fan-out a todos los
// admins cuando una notificacion es admin-target (e.g. ha entrado una
// pairing request federation).
func (r *UserRepository) ListAdminIDs(ctx context.Context) ([]string, error) {
	if r.useSQLite() {
		ids, err := r.sq.ListAdminIDs(ctx)
		if err != nil {
			return nil, fmt.Errorf("list admin ids: %w", err)
		}
		return ids, nil
	}
	ids, err := r.pq.ListAdminIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list admin ids: %w", err)
	}
	return ids, nil
}
