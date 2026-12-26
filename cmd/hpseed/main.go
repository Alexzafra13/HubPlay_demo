// Command hpseed populates a HubPlay SQLite database with synthetic
// catalogue data (movies + IPTV channels) and an admin account, so the
// query / load hot paths can be measured at realistic scale without a
// real media library on disk.
//
// It reuses the production repositories (no schema duplication), so the
// rows it writes are identical to what a real scan would produce.
//
//	go run ./cmd/hpseed -db ./data/hubplay.db -items 5000 -channels 5000
//
// For measuring the FULL app (transcoding, scanning real files, hwaccel,
// frontend) point HubPlay at a real media folder instead — see
// docs/operations/perf-measurement.md.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"
	"uuid"

	"golang.org/x/crypto/bcrypt"

	hubplay "hubplay"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
)

func main() {
	dbPath := flag.String("db", "./hubplay.db", "path to the SQLite database file")
	nItems := flag.Int("items", 5000, "number of movie items to insert")
	nChannels := flag.Int("channels", 5000, "number of IPTV channels to insert")
	guideDays := flag.Int("guide-days", 3, "days of guide for the channels that have one (0 = none)")
	adminUser := flag.String("admin-user", "admin", "admin username to create")
	adminPass := flag.String("admin-pass", "hubplay123", "admin password")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	ctx := context.Background()

	database, err := db.Open(db.DriverSQLite, *dbPath, logger)
	if err != nil {
		fatal("open db", err)
	}
	defer database.Close() //nolint:errcheck
	if err := db.Migrate(db.DriverSQLite, database, hubplay.Migrations(db.DriverSQLite), logger); err != nil {
		fatal("migrate", err)
	}

	users := db.NewUserRepository(db.DriverSQLite, database)
	libs := db.NewLibraryRepository(db.DriverSQLite, database)
	items := db.NewItemRepository(db.DriverSQLite, database)
	channels := db.NewChannelRepository(db.DriverSQLite, database)
	now := time.Now()

	// Admin (owner ⇒ every permission) so the load generator can hit
	// the whole authenticated surface.
	hash, err := bcrypt.GenerateFromPassword([]byte(*adminPass), 12)
	if err != nil {
		fatal("hash password", err)
	}
	admin := &authmodel.User{
		ID: uuid.NewV4().String(), Username: *adminUser, DisplayName: "Seed Admin",
		PasswordHash: string(hash), Role: "admin", IsActive: true, IsOwner: true,
		CreatedAt: now,
	}
	if err := users.Create(ctx, admin); err != nil {
		logger.Warn("admin create failed (may already exist)", "error", err)
	} else {
		fmt.Printf("admin: %s / %s\n", *adminUser, *adminPass)
	}

	// Movies library + N items (each with a video + audio stream, via the
	// same transactional IngestItem the scanner uses).
	movieLib := &librarymodel.Library{
		ID: uuid.NewV4().String(), Name: "Seed Movies", ContentType: "movies",
		ScanMode: "manual", ScanInterval: "6h", CreatedAt: now, UpdatedAt: now,
		Paths: []string{"/seed/movies"},
	}
	if err := libs.Create(ctx, movieLib); err != nil {
		fatal("create movie library", err)
	}
	for i := 0; i < *nItems; i++ {
		id := uuid.NewV4().String()
		title := fmt.Sprintf("Seed Movie %05d", i)
		it := &librarymodel.Item{
			ID: id, LibraryID: movieLib.ID, Type: "movie",
			Title: title, SortTitle: title, Year: 1980 + i%45,
			Path:      fmt.Sprintf("/seed/movies/movie_%05d.mkv", i),
			Container: "matroska,webm", DurationTicks: 72_000_000_000,
			AddedAt: now, UpdatedAt: now, IsAvailable: true,
		}
		streams := []*librarymodel.MediaStream{
			{ItemID: id, StreamIndex: 0, StreamType: "video", Codec: "h264", Width: 1920, Height: 1080},
			{ItemID: id, StreamIndex: 1, StreamType: "audio", Codec: "aac", Channels: 6, Language: "eng"},
		}
		if err := items.IngestItem(ctx, it, streams, nil); err != nil {
			fatal("ingest item", err)
		}
		if i > 0 && i%1000 == 0 {
			fmt.Printf("  %d items...\n", i)
		}
	}
	fmt.Printf("inserted %d movie items\n", *nItems)

	// LiveTV library + M channels.
	tvLib := &librarymodel.Library{
		ID: uuid.NewV4().String(), Name: "Seed LiveTV", ContentType: "livetv",
		ScanMode: "manual", ScanInterval: "6h", CreatedAt: now, UpdatedAt: now,
	}
	if err := libs.Create(ctx, tvLib); err != nil {
		fatal("create livetv library", err)
	}
	epg := db.NewEPGProgramRepository(db.DriverSQLite, database)
	for i := 0; i < *nChannels; i++ {
		ch := seedChannel(i)
		ch.ID, ch.LibraryID, ch.AddedAt = uuid.NewV4().String(), tvLib.ID, now
		if err := channels.Create(ctx, ch); err != nil {
			fatal("create channel", err)
		}
		if ch.TvgID != "" && *guideDays > 0 {
			if err := epg.ReplaceForChannel(ctx, ch.ID, seedGuide(ch.ID, now, *guideDays)); err != nil {
				fatal("create guide", err)
			}
		}
		if i > 0 && i%1000 == 0 {
			fmt.Printf("  %d channels...\n", i)
		}
	}
	fmt.Printf("inserted %d channels\n", *nChannels)
	fmt.Println("seed complete:", *dbPath)
}

var (
	seedCountries = []string{"ES", "UK", "FR", "DE", "IT", "PT", "US", "LATAM"}
	seedGroups    = []string{"TDT", "DEPORTES", "CINE Y SERIES", "INFANTIL", "NOTICIAS", "DOCUMENTALES", "MÚSICA", "24/7"}
	seedNames     = []string{"La 1", "Antena 3", "Telecinco", "laSexta", "M+ LaLiga", "DAZN 1", "Eurosport 2", "Canal Sur", "Clan", "Discovery"}
	seedQualities = []string{"HD", "FHD", "4K", "SD", "FHD HEVC", "HD RAW"}
)

// seedChannel imita la lista de un proveedor: prefijo de país, varias copias
// por calidad, grupos largos, logo, y guía solo en uno de cada tres.
func seedChannel(i int) *iptvmodel.Channel {
	country := seedCountries[i/500%len(seedCountries)]
	ch := &iptvmodel.Channel{
		Name: fmt.Sprintf("%s| %s %d %s", country, seedNames[i/6%len(seedNames)], i/60, seedQualities[i%6]), Number: i + 1,
		GroupName: fmt.Sprintf("%s| %s", country, seedGroups[i/60%len(seedGroups)]),
		LogoURL:   fmt.Sprintf("http://logos.example.invalid/%s/%05d.png", country, i/6),
		StreamURL: fmt.Sprintf("http://example.invalid:8080/live/usuario/clave/%06d.ts", i),
		Country:   country, IsActive: true,
	}
	if i%3 == 0 {
		ch.TvgID = fmt.Sprintf("canal%d.%s", i/6, country)
	}
	return ch
}

func seedGuide(channelID string, now time.Time, days int) []*iptvmodel.EPGProgram {
	start := now.UTC().Truncate(time.Hour).Add(-6 * time.Hour)
	out := make([]*iptvmodel.EPGProgram, 0, days*24)
	for h := range days * 24 {
		at := start.Add(time.Duration(h) * time.Hour)
		out = append(out, &iptvmodel.EPGProgram{
			ID: uuid.NewV4().String(), ChannelID: channelID, Title: fmt.Sprintf("Programa %d", h),
			Description: "Una descripción de las que traen las guías, con un par de frases para que pese lo mismo que una real.",
			Category:    "Entretenimiento", StartTime: at, EndTime: at.Add(time.Hour),
		})
	}
	return out
}

func fatal(msg string, err error) {
	fmt.Fprintf(os.Stderr, "hpseed: %s: %v\n", msg, err)
	os.Exit(1)
}
