package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"hubplay/internal/db/sqlc"
	"hubplay/internal/db/sqlc_pg"
	"hubplay/internal/federation"
)

func (r *Repository) InsertAuditEntry(ctx context.Context, e *federation.AuditEntry) error {
	var err error
	if r.useSQLite() {
		err = r.sq.InsertFederationAuditEntry(ctx, sqlc.InsertFederationAuditEntryParams{
			PeerID:     e.PeerID,
			Method:     e.Method,
			Endpoint:   e.Endpoint,
			StatusCode: int64(e.StatusCode),
			BytesOut:   e.BytesOut,
			ErrorKind:  nullableString(e.ErrorKind),
			DurationMs: sql.NullInt64{Int64: e.DurationMs, Valid: true},
			OccurredAt: e.OccurredAt,
		})
	} else {
		err = r.pq.InsertFederationAuditEntry(ctx, sqlc_pg.InsertFederationAuditEntryParams{
			PeerID:     e.PeerID,
			Method:     e.Method,
			Endpoint:   e.Endpoint,
			StatusCode: int32(e.StatusCode),
			BytesOut:   e.BytesOut,
			ErrorKind:  nullableString(e.ErrorKind),
			DurationMs: sql.NullInt32{Int32: int32(e.DurationMs), Valid: true},
			OccurredAt: e.OccurredAt,
		})
	}
	if err != nil {
		return fmt.Errorf("insert audit entry: %w", err)
	}
	return nil
}

// PruneAuditBefore deletes audit rows older than the cutoff and
// returns the number of rows removed.
func (r *Repository) PruneAuditBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	var (
		n   int64
		err error
	)
	if r.useSQLite() {
		n, err = r.sq.PruneFederationAuditBefore(ctx, cutoff)
	} else {
		n, err = r.pq.PruneFederationAuditBefore(ctx, cutoff)
	}
	if err != nil {
		return 0, fmt.Errorf("prune audit: %w", err)
	}
	return n, nil
}
