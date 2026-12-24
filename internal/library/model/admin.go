package model

// DailyWatchRow es lo que ha visto una persona de un título (película, serie,
// canal…) en un día.
type DailyWatchRow struct {
	Date      string // YYYY-MM-DD en UTC
	UserID    string
	Kind      string // item, channel, online o peer
	TitleID   string
	Type      string // tipo en el catálogo; solo con Kind = item
	Title     string // vacío si ya no está en el catálogo
	PosterURL string // los de Kind = item van aparte, en images
	Seconds   int64
	Videos    int // películas y episodios de al menos un minuto
}

// WatchedTime es tiempo que sumar a lo visto hoy por alguien.
type WatchedTime struct {
	UserID    string
	Kind      string
	MediaID   string
	Title     string
	PosterURL string
	Seconds   int64
}

// LibrarySizeRow resume el espacio en disco de una biblioteca.
type LibrarySizeRow struct {
	LibraryID  string
	TotalBytes int64
	FileCount  int64
}
