package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// HubTVRepository: canales de HubPlay TV y la parrilla de cada día (065).
// Raw SQL, como online_progress: la configuración y la parrilla van en
// JSON que solo entiende el paquete hubtv.
type HubTVRepository struct {
	db     *sql.DB
	driver string
}

func NewHubTVRepository(driver string, database *sql.DB) *HubTVRepository {
	return &HubTVRepository{db: database, driver: driver}
}

type HubTVChannelRow struct {
	ID          string
	Name        string
	Number      int
	Color       string
	Template    string
	ContentJSON string
	OptionsJSON string
	LogoPath    string
	Enabled     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const hubtvChannelCols = `id, name, number, color, template, content_json, options_json, logo_path, enabled, created_at, updated_at`

func (r *HubTVRepository) CreateChannel(ctx context.Context, c HubTVChannelRow) error {
	now := timeNow().UTC()
	_, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver, `INSERT INTO hubtv_channels (`+hubtvChannelCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		c.ID, c.Name, c.Number, c.Color, c.Template, c.ContentJSON, c.OptionsJSON, c.LogoPath, c.Enabled, now, now)
	if err != nil {
		return fmt.Errorf("create hubtv channel: %w", err)
	}
	return nil
}

// UpdateChannel: false si no existe.
func (r *HubTVRepository) UpdateChannel(ctx context.Context, c HubTVChannelRow) (bool, error) {
	res, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver, `UPDATE hubtv_channels SET
		name = ?, number = ?, color = ?, template = ?, content_json = ?, options_json = ?, logo_path = ?,
		enabled = ?, updated_at = ? WHERE id = ?`),
		c.Name, c.Number, c.Color, c.Template, c.ContentJSON, c.OptionsJSON, c.LogoPath, c.Enabled, timeNow().UTC(), c.ID)
	if err != nil {
		return false, fmt.Errorf("update hubtv channel: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteChannel borra también su parrilla (ON DELETE CASCADE).
func (r *HubTVRepository) DeleteChannel(ctx context.Context, id string) (bool, error) {
	res, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver, `DELETE FROM hubtv_channels WHERE id = ?`), id)
	if err != nil {
		return false, fmt.Errorf("delete hubtv channel: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// GetChannel: (nil, nil) si no existe.
func (r *HubTVRepository) GetChannel(ctx context.Context, id string) (*HubTVChannelRow, error) {
	row := r.db.QueryRowContext(ctx, rewritePlaceholders(r.driver,
		`SELECT `+hubtvChannelCols+` FROM hubtv_channels WHERE id = ?`), id)
	c, err := scanHubTVChannel(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return c, err
}

// ListChannels: por número y nombre.
func (r *HubTVRepository) ListChannels(ctx context.Context) ([]HubTVChannelRow, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+hubtvChannelCols+` FROM hubtv_channels ORDER BY number, name`)
	if err != nil {
		return nil, fmt.Errorf("list hubtv channels: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var out []HubTVChannelRow
	for rows.Next() {
		c, err := scanHubTVChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func scanHubTVChannel(s rowScanner) (*HubTVChannelRow, error) {
	var c HubTVChannelRow
	if err := s.Scan(&c.ID, &c.Name, &c.Number, &c.Color, &c.Template, &c.ContentJSON, &c.OptionsJSON,
		&c.LogoPath, &c.Enabled, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	return &c, nil
}

// HubTVDayRow: la parrilla de un día ("2006-01-02").
type HubTVDayRow struct {
	Day      string
	PlanJSON string
}

// Days: los días guardados en [from, to], en orden.
func (r *HubTVRepository) Days(ctx context.Context, channelID, from, to string) ([]HubTVDayRow, error) {
	rows, err := r.db.QueryContext(ctx, rewritePlaceholders(r.driver,
		`SELECT day, plan_json FROM hubtv_days WHERE channel_id = ? AND day >= ? AND day <= ? ORDER BY day`),
		channelID, from, to)
	if err != nil {
		return nil, fmt.Errorf("list hubtv days: %w", err)
	}
	defer rows.Close() //nolint:errcheck
	var out []HubTVDayRow
	for rows.Next() {
		var d HubTVDayRow
		if err := rows.Scan(&d.Day, &d.PlanJSON); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// LastDayBefore: el último día guardado antes de `day`, del que sigue la
// parrilla; (nil, nil) si no hay.
func (r *HubTVRepository) LastDayBefore(ctx context.Context, channelID, day string) (*HubTVDayRow, error) {
	var d HubTVDayRow
	err := r.db.QueryRowContext(ctx, rewritePlaceholders(r.driver,
		`SELECT day, plan_json FROM hubtv_days WHERE channel_id = ? AND day < ? ORDER BY day DESC LIMIT 1`),
		channelID, day).Scan(&d.Day, &d.PlanJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("last hubtv day: %w", err)
	}
	return &d, nil
}

// PutDay guarda un día si no estaba: si dos peticiones lo generan a la
// vez, gana la primera y las dos leen después la misma.
func (r *HubTVRepository) PutDay(ctx context.Context, channelID string, d HubTVDayRow) error {
	_, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver,
		`INSERT INTO hubtv_days (channel_id, day, plan_json, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (channel_id, day) DO NOTHING`),
		channelID, d.Day, d.PlanJSON, timeNow().UTC())
	if err != nil {
		return fmt.Errorf("put hubtv day: %w", err)
	}
	return nil
}

// UpdateDay cambia un día guardado (se repuso un programa que ya no está).
func (r *HubTVRepository) UpdateDay(ctx context.Context, channelID string, d HubTVDayRow) error {
	if _, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver,
		`UPDATE hubtv_days SET plan_json = ? WHERE channel_id = ? AND day = ?`), d.PlanJSON, channelID, d.Day); err != nil {
		return fmt.Errorf("update hubtv day: %w", err)
	}
	return nil
}

// DeleteDaysAfter: al cambiar un canal se rehacen los días que no han
// empezado; el de hoy se queda (lo puede estar viendo alguien).
func (r *HubTVRepository) DeleteDaysAfter(ctx context.Context, channelID, day string) error {
	if _, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver,
		`DELETE FROM hubtv_days WHERE channel_id = ? AND day > ?`), channelID, day); err != nil {
		return fmt.Errorf("delete hubtv days: %w", err)
	}
	return nil
}

// PruneDaysBefore: los días pasados no hacen falta (el estado viaja en el
// último), salvo el anterior a hoy, del que sigue la parrilla.
func (r *HubTVRepository) PruneDaysBefore(ctx context.Context, day string) error {
	if _, err := r.db.ExecContext(ctx, rewritePlaceholders(r.driver,
		`DELETE FROM hubtv_days WHERE day < ?`), day); err != nil {
		return fmt.Errorf("prune hubtv days: %w", err)
	}
	return nil
}
