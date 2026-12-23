package library

import (
	"context"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
)

// CreditsDetector averigua dónde empiezan los créditos finales de cada
// película: por el capítulo si el fichero lo trae y, si no, mirando la
// imagen (credits_frames.go). Va tras cada escaneo, de una en una y sin
// prisa; cada película se mira una vez, salvo que cambie su fichero.
type CreditsDetector struct {
	items    *db.ItemRepository
	chapters *db.ChapterRepository
	credits  *db.MovieCreditsRepository
	bus      *event.Bus
	logger   *slog.Logger
	frames   func(ctx context.Context, path string, from time.Duration) ([]creditsFrame, error)
	mu       sync.Mutex
}

func NewCreditsDetector(
	items *db.ItemRepository,
	chapters *db.ChapterRepository,
	credits *db.MovieCreditsRepository,
	bus *event.Bus,
	logger *slog.Logger,
) *CreditsDetector {
	return &CreditsDetector{
		items: items, chapters: chapters, credits: credits, bus: bus,
		logger: logger.With("module", "credits_detector"), frames: tailFrames,
	}
}

// Start: al acabar un escaneo se miran las películas nuevas. La función
// que devuelve corta lo que esté en marcha y espera a que salga.
func (d *CreditsDetector) Start(parent context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	unsub := d.bus.Subscribe(event.LibraryScanCompleted, func(e event.Event) {
		libID, _ := e.Data["library_id"].(string)
		if libID == "" {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := d.DetectLibrary(ctx, libID); err != nil && ctx.Err() == nil {
				d.logger.Warn("credits detection failed", "library_id", libID, "error", err)
			}
		}()
	})
	return func() {
		unsub()
		cancel()
		wg.Wait()
	}
}

// DetectLibrary mira las películas de la biblioteca que falten.
func (d *CreditsDetector) DetectLibrary(ctx context.Context, libraryID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	movies, err := d.items.ListAll(ctx, librarymodel.ItemFilter{LibraryID: libraryID, Type: "movie"})
	if err != nil {
		return err
	}
	analyzed, err := d.credits.Analyzed(ctx)
	if err != nil {
		return err
	}
	looked, found := 0, 0
	for _, m := range movies {
		if size, ok := analyzed[m.ID]; ok && size == m.Size || !m.IsAvailable || m.DurationTicks <= 0 {
			continue
		}
		// Disco sin montar: se mirará cuando vuelva.
		if _, err := os.Stat(m.Path); err != nil {
			continue
		}
		start, err := d.detect(ctx, m)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			// Se apunta como mirada: volvería a fallar en cada escaneo.
			d.logger.Warn("credits not readable", "item_id", m.ID, "title", m.Title, "error", err)
		}
		if err := d.credits.Put(ctx, m.ID, m.Size, start); err != nil {
			return err
		}
		looked++
		if start > 0 {
			found++
		}
	}
	if looked > 0 {
		d.logger.Info("credits detection done", "library_id", libraryID, "looked", looked, "found", found)
	}
	if found > 0 {
		d.bus.Publish(event.Event{Type: event.MovieCreditsFound, Data: map[string]any{"library_id": libraryID}})
	}
	return nil
}

// detect: en ticks; 0 = no se encuentran.
func (d *CreditsDetector) detect(ctx context.Context, m *librarymodel.Item) (int64, error) {
	chapters, err := d.chapters.ListByItem(ctx, m.ID)
	if err != nil {
		return 0, err
	}
	if start := creditsChapter(m.DurationTicks, chapters); start > 0 {
		return start, nil
	}
	const tick = 100 * time.Nanosecond
	duration := time.Duration(m.DurationTicks) * tick
	frames, err := d.frames(ctx, m.Path, creditsWindow(duration))
	if err != nil {
		return 0, err
	}
	start, ok := findCredits(frames, duration)
	if !ok {
		return 0, nil
	}
	return int64(start / tick), nil
}

// "Ending" y "Outro" no valen: en una película pueden ser el desenlace.
var creditsChapterPattern = regexp.MustCompile(`(?i)^((end|closing|final)\s+)?(credits|titles)\b|^(títulos de )?créditos\b`)

// creditsChapter: el último capítulo de créditos, en la segunda mitad.
func creditsChapter(durationTicks int64, chapters []*librarymodel.Chapter) int64 {
	var start int64
	for _, c := range chapters {
		if c.StartTicks >= durationTicks/2 && creditsChapterPattern.MatchString(strings.TrimSpace(c.Title)) {
			start = c.StartTicks
		}
	}
	return start
}
