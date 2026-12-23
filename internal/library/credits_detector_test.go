package library

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

// scene: fotogramas clave cada 5 s en [from, to).
func scene(from, to time.Duration, black, max int) []creditsFrame {
	var out []creditsFrame
	for at := from; at < to; at += 5 * time.Second {
		out = append(out, creditsFrame{at: at, black: black, max: max})
	}
	return out
}

func join(parts ...[]creditsFrame) (out []creditsFrame) {
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestFindCredits(t *testing.T) {
	const m = time.Minute
	duration := 100 * m
	for name, c := range map[string]struct {
		frames []creditsFrame
		want   time.Duration
		ok     bool
	}{
		"hasta el final": {
			join(scene(85*m, 94*m, 10, 230), scene(94*m, 100*m, 92, 230)), 94 * m, true},
		"un logo en medio no los parte": {
			join(scene(85*m, 94*m, 10, 230), scene(94*m, 97*m, 92, 230), scene(97*m, 97*m+15*time.Second, 40, 230),
				scene(97*m+15*time.Second, 100*m, 92, 230)), 94 * m, true},
		"escena tras los créditos": {
			join(scene(85*m, 93*m, 10, 230), scene(93*m, 98*m, 92, 230), scene(98*m, 100*m, 20, 230)), 93 * m, true},
		"una escena de noche, lejos del final": {
			join(scene(85*m, 88*m, 10, 230), scene(88*m, 90*m, 85, 200), scene(90*m, 100*m, 20, 230)), 0, false},
		"a oscuras y sin letras": {
			join(scene(85*m, 97*m, 10, 230), scene(97*m, 100*m, 95, 60)), 0, false},
		"un fundido a negro corto": {
			join(scene(85*m, 100*m-20*time.Second, 10, 230), scene(100*m-20*time.Second, 100*m, 99, 200)), 0, false},
		"nada": {nil, 0, false},
	} {
		got, ok := findCredits(c.frames, duration)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("%s: %v %v, quería %v %v", name, got, ok, c.want, c.ok)
		}
	}
}

func TestCreditsChapter(t *testing.T) {
	ch := func(start int64, title string) *librarymodel.Chapter {
		return &librarymodel.Chapter{StartTicks: start, Title: title}
	}
	for name, c := range map[string]struct {
		chapters []*librarymodel.Chapter
		want     int64
	}{
		"end credits":            {[]*librarymodel.Chapter{ch(0, "Opening"), ch(90, "End Credits")}, 90},
		"en español":             {[]*librarymodel.Chapter{ch(91, "Créditos finales")}, 91},
		"los del principio no":   {[]*librarymodel.Chapter{ch(2, "Credits"), ch(50, "Chapter 9")}, 0},
		"el desenlace no lo son": {[]*librarymodel.Chapter{ch(80, "Ending")}, 0},
	} {
		if got := creditsChapter(100, c.chapters); got != c.want {
			t.Errorf("%s: %d, quería %d", name, got, c.want)
		}
	}
}

// Con un vídeo de verdad: imagen y después letras blancas sobre negro.
func TestTailFrames_VideoReal(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("sin ffmpeg")
	}
	path := filepath.Join(t.TempDir(), "peli.mkv")
	out, err := exec.Command("ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=s=320x180:r=5:d=60",
		"-f", "lavfi", "-i", "color=black:s=320x180:r=5:d=120,drawbox=x=100:y=60:w=120:h=12:color=white:t=fill",
		"-filter_complex", "[0:v][1:v]concat=n=2:v=1", "-c:v", "mpeg4", "-g", "10", path).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	frames, err := tailFrames(context.Background(), path, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	start, ok := findCredits(frames, 3*time.Minute)
	if !ok || start < 58*time.Second || start > 63*time.Second {
		t.Errorf("créditos en %v (%v), quería el minuto 1", start, ok)
	}
}

func TestCreditsDetector_CadaPeliculaUnaVez(t *testing.T) {
	ctx := context.Background()
	repos := db.NewRepositories(testutil.Driver(), testutil.NewTestDB(t))
	now := time.Now()
	dir := t.TempDir()
	if err := repos.Libraries.Create(ctx, &librarymodel.Library{ID: "lib", Name: "Cine", ContentType: "movies",
		ScanMode: "auto", ScanInterval: "6h", CreatedAt: now, UpdatedAt: now, Paths: []string{dir}}); err != nil {
		t.Fatal(err)
	}
	item := func(id string) *librarymodel.Item {
		return &librarymodel.Item{ID: id, LibraryID: "lib", Type: "movie", Title: id, Path: filepath.Join(dir, id+".mkv"),
			Size: 100, AddedAt: now, UpdatedAt: now, IsAvailable: true, DurationTicks: 100 * 60 * 10_000_000}
	}
	for _, id := range []string{"imagen", "capitulo", "sinDisco"} {
		if err := repos.Items.Create(ctx, item(id)); err != nil {
			t.Fatal(err)
		}
		if id != "sinDisco" {
			if err := os.WriteFile(filepath.Join(dir, id+".mkv"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := repos.Chapters.Replace(ctx, "capitulo", []librarymodel.Chapter{
		{StartTicks: 95 * 60 * 10_000_000, EndTicks: 100 * 60 * 10_000_000, Title: "End Credits"}}); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := event.NewBus(log)
	told := make(chan struct{}, 4)
	defer bus.Subscribe(event.MovieCreditsFound, func(event.Event) { told <- struct{}{} })()
	looked := 0
	d := NewCreditsDetector(repos.Items, repos.Chapters, repos.MovieCredits, bus, log)
	d.frames = func(_ context.Context, _ string, from time.Duration) ([]creditsFrame, error) {
		looked++
		if from != 85*time.Minute {
			t.Errorf("se mira desde %v", from)
		}
		return scene(94*time.Minute, 100*time.Minute, 92, 230), nil
	}

	for range 2 {
		if err := d.DetectLibrary(ctx, "lib"); err != nil {
			t.Fatal(err)
		}
	}

	starts, err := repos.MovieCredits.Starts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const min = 60 * 10_000_000
	if len(starts) != 2 || starts["imagen"] != 94*min || starts["capitulo"] != 95*min {
		t.Errorf("créditos: %v", starts)
	}
	if looked != 1 {
		t.Errorf("miró la imagen %d veces: la del capítulo no hace falta, y la segunda pasada tampoco", looked)
	}
	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Error("no avisó de los créditos encontrados")
	}

	// Otro fichero en su sitio: se vuelve a mirar.
	changed := item("imagen")
	changed.Size = 200
	if err := repos.Items.Update(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if err := d.DetectLibrary(ctx, "lib"); err != nil {
		t.Fatal(err)
	}
	if looked != 2 {
		t.Errorf("con el fichero cambiado hay que volver a mirar: %d", looked)
	}
}
