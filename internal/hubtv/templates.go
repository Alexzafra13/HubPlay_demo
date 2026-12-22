package hubtv

import "time"

// Plantillas estándar que elige el admin. Con "empezar en punto", cada
// franja (salvo la madrugada) empieza a su hora y el hueco de antes es
// continuidad; sin él, la parrilla fluye y la franja solo dice qué toca.

const (
	TemplateCinema   = "cinema"
	TemplateSeries   = "series"
	TemplateGeneral  = "general"
	TemplateThematic = "thematic"
	TemplateKids     = "kids"
)

func at(h, m int) time.Duration { return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute }

var weekend = []time.Weekday{time.Friday, time.Saturday}

var templates = map[string][]Block{
	// Cine: películas todo el día; sobremesa a las 15:00 y estreno a las 22:00.
	TemplateCinema: {
		{Start: 0, Kind: BlockMovies, Pick: PickRandom},
		{Start: at(15, 0), Kind: BlockMovies, Pick: PickRandom, Fixed: true, Session: SessionAfternoon},
		{Start: at(22, 0), Kind: BlockMovies, Pick: PickPremiere, Fixed: true, Session: SessionPrime},
	},
	// Series: maratón por la mañana, episodios por la tarde y noche; los
	// viernes y sábados, película a las 22:00.
	TemplateSeries: {
		{Start: 0, Kind: BlockSeries},
		{Start: at(9, 0), Kind: BlockSeries, Fixed: true},
		{Start: at(16, 0), Kind: BlockSeries, Fixed: true},
		{Start: at(22, 0), Kind: BlockMovies, Pick: PickPremiere, Fixed: true, Session: SessionPrime, Weekdays: weekend},
	},
	// Generalista: series por la mañana, película a las 15:00, series por
	// la tarde, estreno a las 22:00 y reposiciones de madrugada.
	TemplateGeneral: {
		{Start: 0, Kind: BlockAny, Pick: PickRandom},
		{Start: at(9, 0), Kind: BlockSeries, Fixed: true},
		{Start: at(15, 0), Kind: BlockMovies, Pick: PickRandom, Fixed: true, Session: SessionAfternoon},
		{Start: at(17, 0), Kind: BlockSeries, Fixed: true},
		{Start: at(22, 0), Kind: BlockMovies, Pick: PickPremiere, Fixed: true, Session: SessionPrime},
	},
	// Temático: lo elegido (una saga, un género, una serie) todo el día.
	TemplateThematic: {
		{Start: 0, Kind: BlockAny, Pick: PickRandom},
	},
	// Infantil: dibujos por la mañana y la tarde, película a las 15:00 y
	// a las 20:00 (pronto), y de madrugada lo que haya.
	TemplateKids: {
		{Start: 0, Kind: BlockAny, Pick: PickRandom},
		{Start: at(8, 0), Kind: BlockSeries, Fixed: true},
		{Start: at(15, 0), Kind: BlockMovies, Pick: PickRandom, Fixed: true, Session: SessionAfternoon},
		{Start: at(17, 0), Kind: BlockSeries, Fixed: true},
		{Start: at(20, 0), Kind: BlockMovies, Pick: PickPremiere, Fixed: true, Session: SessionFamily},
	},
}

// TemplateBlocks: las franjas de una plantilla; ok=false si no existe.
func TemplateBlocks(id string) ([]Block, bool) {
	b, ok := templates[id]
	return b, ok
}
