package db

import (
	"context"
	"database/sql"
	"fmt"
	iptvmodel "hubplay/internal/iptv/model"
	"slices"
	"strings"
)

// UserChannelOrderRepository wraps the `user_channel_order` table
// dual-dialect. Pattern B (raw SQL with RewritePlaceholders) because
// sqlc 1.31.1 truncates the trailing identifier of queries ending
// in `ORDER BY ... ASC` — half of the queries here would have been
// silently corrupted at generation time. See docs/CONVENTIONS.md.
type UserChannelOrderRepository struct {
	db     *sql.DB
	driver string
}

func NewUserChannelOrderRepository(driver string, database *sql.DB) *UserChannelOrderRepository {
	return &UserChannelOrderRepository{db: database, driver: driver}
}

// Upsert writes (or replaces) a single override row. The personalisation
// endpoint composes a full ordering as a series of upserts inside a
// transaction (see ReplaceAll below) — single Upsert is exposed for
// surgical edits like the per-channel "hide" toggle.
func (r *UserChannelOrderRepository) Upsert(ctx context.Context, userID string, e iptvmodel.UserChannelOrderEntry) error {
	now := timeNow().UTC()
	query := RewritePlaceholders(r.driver, `
		INSERT INTO user_channel_order (user_id, channel_id, position, joint, hidden, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, channel_id) DO UPDATE SET
			position   = excluded.position,
			joint      = excluded.joint,
			hidden     = excluded.hidden,
			updated_at = excluded.updated_at`)
	if _, err := r.db.ExecContext(ctx, query, userID, e.ChannelID, e.Position, boolToInt64(e.Joint), r.hidden(e.Hidden), now); err != nil {
		return fmt.Errorf("upsert user_channel_order: %w", err)
	}
	return nil
}

// hidden es BOOLEAN en Postgres e INTEGER 0/1 en SQLite.
func (r *UserChannelOrderRepository) hidden(b bool) any {
	if IsPostgres(r.driver) {
		return b
	}
	return boolToInt64(b)
}

// Delete removes a single override. After this call the user sees
// that channel's admin-provided number and visibility again.
func (r *UserChannelOrderRepository) Delete(ctx context.Context, userID, channelID string) error {
	query := RewritePlaceholders(r.driver,
		`DELETE FROM user_channel_order WHERE user_id = ? AND channel_id = ?`)
	if _, err := r.db.ExecContext(ctx, query, userID, channelID); err != nil {
		return fmt.Errorf("delete user_channel_order: %w", err)
	}
	return nil
}

// Reset wipes every override row for a user. The "Restore admin's
// order" button calls this — much cheaper than streaming the whole
// channel list back through Upsert with default values.
func (r *UserChannelOrderRepository) Reset(ctx context.Context, userID string) error {
	query := RewritePlaceholders(r.driver,
		`DELETE FROM user_channel_order WHERE user_id = ?`)
	if _, err := r.db.ExecContext(ctx, query, userID); err != nil {
		return fmt.Errorf("reset user_channel_order: %w", err)
	}
	return nil
}

// List returns every override a user has, ordered by their chosen
// position. Used by the personalisation panel to render which
// channels the user has touched and which still inherit the admin
// defaults.
func (r *UserChannelOrderRepository) List(ctx context.Context, userID string) ([]iptvmodel.UserChannelOrderEntry, error) {
	query := RewritePlaceholders(r.driver, `
		SELECT user_id, channel_id, position, joint, hidden, updated_at
		FROM user_channel_order
		WHERE user_id = ?
		ORDER BY position ASC, channel_id ASC`)
	rows, err := r.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list user_channel_order: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	out := []iptvmodel.UserChannelOrderEntry{}
	for rows.Next() {
		var e iptvmodel.UserChannelOrderEntry
		if err := rows.Scan(&e.UserID, &e.ChannelID, &e.Position, &e.Joint, &e.Hidden, &e.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan user_channel_order: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ReplaceAll installs the provided ordering atomically, replacing the
// user's overrides in the libraries those channels belong to. Used by
// the panel's "Save order" button, which sends one whole library: the
// user's order in the other ones stays as it was.
//
// Channels of those libraries NOT present in `entries` are left without
// an override row — they fall through to the admin defaults. That's the only
// way the user can opt back into the admin's ordering for a subset
// of channels without nuking the entire personalisation.
func (r *UserChannelOrderRepository) ReplaceAll(ctx context.Context, userID string, entries []iptvmodel.UserChannelOrderEntry) error {
	// Sin canales no se sabe de qué lista habla: se borra todo.
	if len(entries) == 0 {
		return r.Reset(ctx, userID)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	del := `
		DELETE FROM user_channel_order
		WHERE user_id = ? AND channel_id IN (
			SELECT id FROM channels WHERE library_id IN (
				SELECT library_id FROM channels WHERE id IN (?` + strings.Repeat(", ?", len(entries)-1) + `)))`
	delArgs := []any{userID}
	for _, e := range entries {
		delArgs = append(delArgs, e.ChannelID)
	}
	if _, err := tx.ExecContext(ctx, RewritePlaceholders(r.driver, del), delArgs...); err != nil {
		return fmt.Errorf("clear user_channel_order: %w", err)
	}

	now := timeNow().UTC()
	rows := make([][]any, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, []any{userID, e.ChannelID, e.Position, boolToInt64(e.Joint), r.hidden(e.Hidden), now})
	}
	if err := insertRows(ctx, tx, r.driver, "user_channel_order (user_id, channel_id, position, joint, hidden, updated_at)", rows); err != nil {
		return fmt.Errorf("insert user_channel_order batch: %w", err)
	}
	return tx.Commit()
}

// insertRows mete muchas filas con pocas sentencias: una por fila tardaría
// demasiado y una sola para todas pasa del máximo de parámetros.
func insertRows(ctx context.Context, tx *sql.Tx, driver, into string, rows [][]any) error {
	for batch := range slices.Chunk(rows, 1000) {
		tuple := "(?" + strings.Repeat(", ?", len(batch[0])-1) + ")"
		query := "INSERT INTO " + into + " VALUES " + tuple + strings.Repeat(", "+tuple, len(batch)-1)
		if _, err := tx.ExecContext(ctx, rewritePlaceholders(driver, query), slices.Concat(batch...)...); err != nil {
			return err
		}
	}
	return nil
}
