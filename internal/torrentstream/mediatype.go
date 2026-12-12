package torrentstream

// MediaType decide a qué biblioteca va una descarga (películas o series).
type MediaType string

const (
	MediaTypeMovie  MediaType = "movie"
	MediaTypeSeries MediaType = "series"
)
