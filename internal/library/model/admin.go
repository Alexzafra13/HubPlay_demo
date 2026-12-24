package model

// DailyWatchRow es lo visto de un título (película o serie) en un día.
type DailyWatchRow struct {
	Date      string // YYYY-MM-DD en UTC
	ItemID    string
	Type      string
	Title     string
	Available bool
	Minutes   int
	Sessions  int // pares (usuario, vídeo)
}

// LibrarySizeRow resume el espacio en disco de una biblioteca.
type LibrarySizeRow struct {
	LibraryID  string
	TotalBytes int64
	FileCount  int64
}
