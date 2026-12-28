package db

import librarymodel "hubplay/internal/library/model"

// Lo que se pinta de cada título en un estudio, una saga o una persona.
// `m` es metadata; el primer parámetro de la consulta es el usuario.
const (
	titleCardColumns = `
			    i.id, i.type, i.title, COALESCE(i.year, 0),
			    COALESCE(img.id, ''), COALESCE(bd.id, ''), COALESCE(m.overview, ''),
			    COALESCE(i.duration_ticks, 0), COALESCE(i.community_rating, 0),
			    COALESCE(ud.position_ticks, 0), COALESCE(ud.completed, FALSE)`

	titleCardJoins = `
			LEFT JOIN images img
			    ON img.item_id = i.id AND img.type = 'primary' AND img.is_primary
			LEFT JOIN images bd
			    ON bd.item_id = i.id AND bd.type = 'backdrop' AND bd.is_primary
			LEFT JOIN user_data ud
			    ON ud.item_id = i.id AND ud.user_id = ?`
)

// titleCardDest son los destinos de Scan, en el orden de titleCardColumns.
func titleCardDest(c *librarymodel.TitleCard) []any {
	return []any{&c.ID, &c.Type, &c.Title, &c.Year, &c.PrimaryImageID, &c.BackdropImageID,
		&c.Overview, &c.DurationTicks, &c.Rating, &c.PositionTicks, &c.Completed}
}
