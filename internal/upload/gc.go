package upload

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	tushandler "github.com/tus/tusd/v2/pkg/handler"

	"hubplay/internal/clock"
)

// GC cierra las subidas abandonadas: carpetas `<staging>/<usuario>/<subida>/`
// sin escribir desde hace más de staleAfter (el servidor se reinició a mitad,
// o el navegador se cerró). Las da por canceladas con Service.Aborted, que
// además de borrar los ficheros devuelve la cuota. Una subida viva toca su
// fichero a cada trozo, así que nunca parece abandonada.
type GC struct {
	svc        *Service
	staging    *StagingDir
	logger     *slog.Logger
	interval   time.Duration
	staleAfter time.Duration
	clock      clock.Clock
}

// NewGC: staleAfter muy corto borraría subidas en pausa que se quieren
// retomar; producción usa 24 h.
func NewGC(svc *Service, interval, staleAfter time.Duration, logger *slog.Logger) *GC {
	return &GC{
		svc:        svc,
		staging:    svc.staging,
		logger:     logger.With("module", "upload-gc"),
		interval:   interval,
		staleAfter: staleAfter,
		clock:      svc.clock,
	}
}

// discard cierra una subida abandonada con lo que tusd guardó de ella. Sin
// `.info` legible no se sabe cuánto reservó: solo se borra.
func (g *GC) discard(ctx context.Context, userID, uploadID string) error {
	in, err := g.readInfo(uploadID)
	if err != nil {
		return g.staging.RemoveUpload(userID, uploadID)
	}
	g.svc.Aborted(ctx, in)
	return nil
}

func (g *GC) readInfo(uploadID string) (FinishInput, error) {
	raw, err := os.ReadFile(g.staging.infoPath(uploadID))
	if err != nil {
		return FinishInput{}, err
	}
	var info tushandler.FileInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return FinishInput{}, err
	}
	return finishInput(info, g.staging.Root()), nil
}

// unfinished son las subidas con todos sus bytes que el servidor no llegó a
// llevar a la biblioteca antes de apagarse.
func (g *GC) unfinished() []FinishInput {
	infos, _ := filepath.Glob(g.staging.infoPath("*"))
	var out []FinishInput
	for _, path := range infos {
		in, err := g.readInfo(strings.TrimSuffix(filepath.Base(path), ".info"))
		if err != nil {
			continue
		}
		if st, err := os.Stat(in.SourcePath); err == nil && st.Size() == in.Size {
			out = append(out, in)
		}
	}
	return out
}

// Start termina lo que quedó a medias y arranca el bucle de limpieza, que
// para con ctx. Hay que llamarla antes de aceptar subidas: una que acabe
// ahora ya la está atendiendo Finish. La primera limpieza espera 30 s para no
// competir con el arranque.
func (g *GC) Start(ctx context.Context) {
	if g.interval <= 0 || g.staleAfter <= 0 {
		g.logger.Warn("upload GC disabled — non-positive interval or staleAfter")
		return
	}
	g.logger.Info("upload GC started",
		"interval", g.interval, "stale_after", g.staleAfter)

	unfinished := g.unfinished()
	go func() {
		for _, in := range unfinished {
			g.logger.Info("finishing upload interrupted by a restart", "user", in.UserID, "upload", in.UploadID)
			// Sin cancelar: un apagado a mitad la daría por mala y la borraría.
			g.svc.Finish(context.WithoutCancel(ctx), in)
		}
		// Primera pasada diferida para no competir con el boot.
		select {
		case <-time.After(30 * time.Second):
		case <-ctx.Done():
			return
		}
		g.sweep(ctx)

		ticker := time.NewTicker(g.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				g.sweep(ctx)
			case <-ctx.Done():
				g.logger.Info("upload GC stopped")
				return
			}
		}
	}()
}

// sweep recorre <staging>/<user>/<upload> y borra los directorios
// huérfanos. No usa filepath.Walk para evitar recursión accidental
// (queremos exactamente 2 niveles, no más).
func (g *GC) sweep(ctx context.Context) {
	root := g.staging.Root()
	users, err := os.ReadDir(root)
	if err != nil {
		g.logger.Warn("sweep: read staging root failed", "error", err)
		return
	}

	cutoff := g.clock.Now().Add(-g.staleAfter)
	deleted, scanned := 0, 0

	for _, userEnt := range users {
		if !userEnt.IsDir() {
			continue
		}
		userDir := filepath.Join(root, userEnt.Name())
		uploads, err := os.ReadDir(userDir)
		if err != nil {
			g.logger.Warn("sweep: read user dir failed",
				"path", userDir, "error", err)
			continue
		}

		for _, uploadEnt := range uploads {
			if ctx.Err() != nil {
				return // shutdown a media pasada — ok.
			}
			if !uploadEnt.IsDir() {
				continue
			}
			scanned++
			uploadDir := filepath.Join(userDir, uploadEnt.Name())
			stale, err := g.isStale(uploadDir, cutoff)
			if err != nil {
				g.logger.Warn("sweep: stat failed",
					"path", uploadDir, "error", err)
				continue
			}
			if !stale {
				continue
			}
			if err := g.discard(ctx, userEnt.Name(), uploadEnt.Name()); err != nil {
				g.logger.Warn("sweep: remove failed",
					"path", uploadDir, "error", err)
				continue
			}
			deleted++
			g.logger.Info("sweep: removed orphan upload",
				"user", userEnt.Name(), "upload", uploadEnt.Name())
		}

		// Si el dir del usuario quedó vacío tras los borrados, también
		// lo limpiamos — un usuario sin uploads no necesita estructura
		// fantasma. ReadDir + check de longitud es barato.
		if remaining, err := os.ReadDir(userDir); err == nil && len(remaining) == 0 {
			_ = os.Remove(userDir)
		}
	}

	if deleted > 0 || scanned > 0 {
		g.logger.Info("sweep complete",
			"scanned", scanned, "deleted", deleted)
	}
}

// isStale devuelve true si TODOS los ficheros dentro de `dir` tienen
// modtime <= cutoff. Un único fichero modificado recientemente
// (chunk en escritura) protege el dir entero — preferimos sobre-
// conservador a borrar un upload activo.
//
// No es recursivo: el layout es `<dir>/<filename>` plano (blob,
// .info, posibles intermedios). Suficiente.
func (g *GC) isStale(dir string, cutoff time.Time) (bool, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	if len(ents) == 0 {
		// Dir vacío — borrable.
		return true, nil
	}
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			return false, err
		}
		if info.ModTime().After(cutoff) {
			return false, nil
		}
	}
	return true, nil
}
