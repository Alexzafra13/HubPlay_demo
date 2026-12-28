package media

import librarymodel "hubplay/internal/library/model"

// titleCard es un título en la página de un estudio, una saga o una persona:
// lo de la carátula y lo que la tele enseña a pantalla completa al enfocarlo.
// Lo que no se sabe no va.
func titleCard(c *librarymodel.TitleCard) map[string]any {
	card := map[string]any{
		"id":    c.ID,
		"type":  c.Type,
		"title": c.Title,
	}
	if c.Year > 0 {
		card["year"] = c.Year
	}
	if c.PrimaryImageID != "" {
		card["poster_url"] = "/api/v1/images/file/" + c.PrimaryImageID
	}
	if c.BackdropImageID != "" {
		card["backdrop_url"] = "/api/v1/images/file/" + c.BackdropImageID
	}
	if c.Overview != "" {
		card["overview"] = c.Overview
	}
	if c.DurationTicks > 0 {
		card["duration_ticks"] = c.DurationTicks
	}
	if c.Rating > 0 {
		card["community_rating"] = c.Rating
	}
	if c.PositionTicks > 0 {
		card["position_ticks"] = c.PositionTicks
	}
	if c.Completed {
		card["played"] = true
	}
	return card
}
