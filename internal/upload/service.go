package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/clock"
	"hubplay/internal/event"
	"hubplay/internal/probe"
)

// Dependencias como interfaces locales: los repos y el bus las cumplen sin
// saberlo, los tests usan fakes y el paquete no importa internal/db.

// UserStore es lo que la subida necesita del repo de usuarios.
type UserStore interface {
	GetByID(ctx context.Context, id string) (*authmodel.User, error)
	ReserveUploadBytes(ctx context.Context, id string, delta int64) error
	ReleaseUploadBytes(ctx context.Context, id string, delta int64) error
}

// AuditRow es una fila de upload_audit (migración 054). El composition root
// la convierte a db.UploadAuditRow.
type AuditRow struct {
	ID           string
	UserID       string
	LibraryID    string // vacío si no llegó a la biblioteca
	OriginalName string
	FinalPath    string // vacío si no llegó a la biblioteca
	Bytes        int64
	SHA256       string
	MimeDetected string
	Outcome      string // accepted | rejected | aborted | error
	ErrorMessage string
	StartedAt    time.Time
	FinishedAt   time.Time
	DurationMs   int64
}

// AuditStore guarda las filas de auditoría.
type AuditStore interface {
	Insert(ctx context.Context, row AuditRow) error
}

// EventPublisher es el lado de publicar del bus (event.Bus).
type EventPublisher interface {
	Publish(e event.Event)
}

// Prober envuelve ffprobe.
type Prober interface {
	Probe(ctx context.Context, path string) (*probe.Result, error)
}

// Config son los límites de la subida.
type Config struct {
	// MaxUploadBytes: tope por fichero, aparte de la cuota del usuario.
	// 0 = sin tope.
	MaxUploadBytes int64
	// MinDurationMs: duración mínima de un vídeo según ffprobe. Corta
	// ficheros que pasan la firma y ffprobe pero no son una película.
	MinDurationMs int64
}

// DefaultConfig son los valores si el YAML no dice nada.
func DefaultConfig() Config {
	return Config{
		MaxUploadBytes: 50 << 30, // 50 GiB
		MinDurationMs:  1000,
	}
}

// Service lleva una subida desde que tusd la crea hasta que el fichero está
// en la biblioteca: PreCreate valida y reserva cuota; Finish valida el
// contenido, lo mueve, audita y avisa al escáner.
type Service struct {
	cfg     Config
	staging *StagingDir
	users   UserStore
	audit   AuditStore
	bus     EventPublisher
	picker  *LibraryPicker
	prober  Prober
	logger  *slog.Logger
	clock   clock.Clock
	// claimed: destinos que otra subida está escribiendo ahora mismo. Copiar
	// entre discos tarda, y dos con el mismo nombre elegían el mismo hueco.
	claimed sync.Map
}

// NewService entra en pánico con una dependencia nil (fallo de arranque,
// mejor que un nil-deref en la primera subida). clk nil = reloj real.
func NewService(cfg Config, staging *StagingDir, users UserStore, audit AuditStore, bus EventPublisher, picker *LibraryPicker, prober Prober, clk clock.Clock, logger *slog.Logger) *Service {
	if staging == nil || users == nil || audit == nil || bus == nil || picker == nil || prober == nil || logger == nil {
		panic("upload.NewService: nil dependency")
	}
	if clk == nil {
		clk = clock.New()
	}
	return &Service{
		cfg:     cfg,
		staging: staging,
		users:   users,
		audit:   audit,
		bus:     bus,
		picker:  picker,
		prober:  prober,
		logger:  logger.With("module", "upload"),
		clock:   clk,
	}
}

// PreCreateInput sale de la petición tus de creación y su metadata.
type PreCreateInput struct {
	UserID        string
	UploadID      string
	OriginalName  string
	Size          int64
	LibraryIDHint string
	Subpath       string // carpeta dentro de la biblioteca; "" = raíz
	Overwrite     bool   // pisar un fichero con el mismo nombre
}

// PreCreateResult lleva el nombre saneado con el que se guardará y si puede
// pisar al que haya.
type PreCreateResult struct {
	SanitizedName string
	Overwrite     bool
}

// PreCreate valida la subida y reserva su cuota. Las comprobaciones baratas
// van antes que la reserva para no reservar y deshacer.
func (s *Service) PreCreate(ctx context.Context, in PreCreateInput) (PreCreateResult, error) {
	user, err := s.users.GetByID(ctx, in.UserID)
	if err != nil {
		return PreCreateResult{}, fmt.Errorf("look up user: %w", err)
	}
	switch {
	case !user.IsActive:
		return PreCreateResult{}, errors.New("user is not active")
	case !user.Can(authmodel.PermUpload):
		return PreCreateResult{}, errors.New("user lacks upload permission")
	case in.Size <= 0:
		return PreCreateResult{}, errors.New("upload size must be positive")
	case s.cfg.MaxUploadBytes > 0 && in.Size > s.cfg.MaxUploadBytes:
		return PreCreateResult{}, fmt.Errorf("upload exceeds server max (%d bytes)", s.cfg.MaxUploadBytes)
	}

	name := SanitizeFilename(in.OriginalName)
	if name == "" {
		return PreCreateResult{}, errors.New("filename is invalid or empty after sanitisation")
	}
	if err := ValidateExtension(name); err != nil {
		return PreCreateResult{}, err
	}
	if _, err := CleanSubpath(in.Subpath); err != nil {
		return PreCreateResult{}, err
	}
	// Se repite en Finish, pero sin biblioteca donde dejarlo es mejor
	// decirlo ahora que después de subir 50 GB.
	if _, err := s.picker.PickDestination(ctx, in.UserID, in.LibraryIDHint, allowedExtensions[ExtensionLower(name)]); err != nil {
		return PreCreateResult{}, fmt.Errorf("pick library: %w", err)
	}

	// Atómica en el repo: falla también si le quitaron can_upload entre
	// la lectura de arriba y aquí.
	if err := s.users.ReserveUploadBytes(ctx, in.UserID, in.Size); err != nil {
		return PreCreateResult{}, fmt.Errorf("reserve upload bytes: %w", err)
	}

	s.logger.Info("upload pre-create accepted",
		"user_id", in.UserID, "upload_id", in.UploadID, "sanitized_name", name, "size", in.Size)
	return PreCreateResult{
		SanitizedName: name,
		// Pisar es borrar lo que hay: pide lo mismo que borrar un fichero.
		Overwrite: in.Overwrite && user.Can(authmodel.PermManageLibraries),
	}, nil
}

// PreCreateRollback devuelve la cuota si algo falla entre PreCreate y la
// creación real del upload.
func (s *Service) PreCreateRollback(ctx context.Context, userID string, bytes int64) {
	if err := s.users.ReleaseUploadBytes(ctx, userID, bytes); err != nil {
		s.logger.Warn("pre-create rollback failed", "user_id", userID, "bytes", bytes, "error", err)
	}
}

// FinishInput es la subida ya completa en staging; los datos de PreCreate
// vienen de la metadata que tusd guarda en su .info.
type FinishInput struct {
	UserID        string
	UploadID      string
	OriginalName  string
	SanitizedName string
	LibraryIDHint string
	Subpath       string // carpeta dentro de la biblioteca; "" = raíz
	// Overwrite pisa un fichero con el mismo nombre. Solo si el usuario lo
	// confirmó en la web; si no, se añade un sufijo -N.
	Overwrite  bool
	Size       int64
	SourcePath string
	StartedAt  time.Time
}

// FinishResult resume el pipeline; la fila de auditoría ya está escrita.
type FinishResult struct {
	Outcome      string // accepted | rejected | error
	LibraryID    string
	FinalPath    string // vacío si no llegó a la biblioteca
	MimeDetected string
	SHA256       string
	DurationMs   int64
	ErrorMessage string
}

// Finish corre el pipeline de forma síncrona (el handler tusd lo lanza en
// una goroutine): validating (firma) → probing (ffprobe, solo vídeo) →
// moving → indexing (ItemAdded para el escáner). Cada fase se publica por
// el bus. "rejected" es culpa del fichero; "error", del servidor. En ambos
// casos se devuelve la cuota y se borra el staging.
func (s *Service) Finish(ctx context.Context, in FinishInput) FinishResult {
	started := in.StartedAt
	if started.IsZero() {
		started = s.clock.Now().UTC()
	}
	var res FinishResult
	done := func(outcome, errMsg, libraryID, finalPath string) FinishResult {
		res.Outcome, res.ErrorMessage, res.LibraryID, res.FinalPath = outcome, errMsg, libraryID, finalPath
		s.finalize(ctx, in, started, res)
		return res
	}

	s.publishPhase(in, "validating")
	if err := ValidateExtension(in.SanitizedName); err != nil {
		return done("rejected", err.Error(), "", "")
	}
	kind, mime, err := sniffKind(in.SourcePath)
	if err != nil {
		return done("rejected", "sniff: "+err.Error(), "", "")
	}
	res.MimeDetected = mime

	if kind == KindVideo { // los subtítulos no pasan por ffprobe
		s.publishPhase(in, "probing")
		probed, err := s.prober.Probe(ctx, in.SourcePath)
		if err != nil {
			return done("rejected", "ffprobe: "+err.Error(), "", "")
		}
		res.DurationMs = probed.Format.Duration.Milliseconds()
		if res.DurationMs < s.cfg.MinDurationMs {
			return done("rejected", fmt.Sprintf("duration %dms below min %dms", res.DurationMs, s.cfg.MinDurationMs), "", "")
		}
	}

	// El hash es solo para la auditoría: si falla, se sigue.
	if h, err := hashFile(in.SourcePath); err == nil {
		res.SHA256 = h
	} else {
		s.logger.Warn("sha256 failed", "upload_id", in.UploadID, "error", err)
	}

	s.publishPhase(in, "moving")
	lib, err := s.picker.PickDestination(ctx, in.UserID, in.LibraryIDHint, kind)
	if err != nil {
		return done("rejected", "pick library: "+err.Error(), "", "")
	}
	target, err := s.place(in, lib.Paths[0])
	if err != nil {
		return done("error", err.Error(), lib.ID, "")
	}

	s.publishPhase(in, "indexing")
	s.bus.Publish(event.Event{Type: event.ItemAdded, Data: map[string]any{
		"library_id": lib.ID, "path": target, "source": "upload",
	}})
	return done("accepted", "", lib.ID, target)
}

// place mueve el fichero de staging a su carpeta de la biblioteca y
// devuelve la ruta final.
func (s *Service) place(in FinishInput, libraryRoot string) (string, error) {
	dir, err := ResolveSubpath(libraryRoot, in.Subpath)
	if err != nil {
		return "", fmt.Errorf("resolve subpath: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create target dir: %w", err)
	}
	target := filepath.Join(dir, in.SanitizedName)
	if !in.Overwrite {
		if target, err = s.claimFreeTarget(dir, in.SanitizedName); err != nil {
			return "", fmt.Errorf("resolve target: %w", err)
		}
		defer s.claimed.Delete(target)
	}
	if err := s.staging.MoveTo(in.SourcePath, target, in.Overwrite); err != nil {
		return "", fmt.Errorf("move: %w", err)
	}
	return target, nil
}

// finalize audita, publica el resultado y, si la subida no entró, devuelve
// la cuota. El staging se borra siempre: aceptada ya se movió, y rechazada
// ocuparía disco hasta que pasara el GC (24 h).
func (s *Service) finalize(ctx context.Context, in FinishInput, started time.Time, res FinishResult) {
	now := s.clock.Now().UTC()
	_ = s.audit.Insert(ctx, AuditRow{
		ID:           RandomID(),
		UserID:       in.UserID,
		LibraryID:    res.LibraryID,
		OriginalName: in.OriginalName,
		FinalPath:    res.FinalPath,
		Bytes:        in.Size,
		SHA256:       res.SHA256,
		MimeDetected: res.MimeDetected,
		Outcome:      res.Outcome,
		ErrorMessage: res.ErrorMessage,
		StartedAt:    started,
		FinishedAt:   now,
		DurationMs:   now.Sub(started).Milliseconds(),
	})
	_ = s.staging.RemoveUpload(in.UserID, in.UploadID)

	if res.Outcome == "accepted" {
		s.bus.Publish(event.Event{Type: event.UploadDone, Data: map[string]any{
			"id": in.UploadID, "user_id": in.UserID, "library_id": res.LibraryID, "final_path": res.FinalPath,
		}})
		return
	}
	if err := s.users.ReleaseUploadBytes(ctx, in.UserID, in.Size); err != nil {
		s.logger.Warn("release upload bytes failed", "user_id", in.UserID, "bytes", in.Size, "error", err)
	}
	s.publishError(in, res.ErrorMessage)
}

// Aborted cierra una subida que el cliente canceló (DELETE de tus):
// auditoría, cuota y staging. Nadie espera respuesta: los fallos se loguean.
func (s *Service) Aborted(ctx context.Context, in FinishInput) {
	started := in.StartedAt
	if started.IsZero() {
		started = s.clock.Now().UTC()
	}
	now := s.clock.Now().UTC()
	_ = s.audit.Insert(ctx, AuditRow{
		ID:           RandomID(),
		UserID:       in.UserID,
		OriginalName: in.OriginalName,
		Bytes:        in.Size,
		Outcome:      "aborted",
		ErrorMessage: "client cancelled or disconnected",
		StartedAt:    started,
		FinishedAt:   now,
		DurationMs:   now.Sub(started).Milliseconds(),
	})
	if err := s.users.ReleaseUploadBytes(ctx, in.UserID, in.Size); err != nil {
		s.logger.Warn("abort release failed", "user_id", in.UserID, "bytes", in.Size, "error", err)
	}
	_ = s.staging.RemoveUpload(in.UserID, in.UploadID)
	s.publishError(in, "aborted")
}

func (s *Service) publishPhase(in FinishInput, phase string) {
	s.bus.Publish(event.Event{Type: event.UploadPhase, Data: map[string]any{
		"id": in.UploadID, "user_id": in.UserID, "phase": phase,
	}})
}

func (s *Service) publishError(in FinishInput, reason string) {
	s.bus.Publish(event.Event{Type: event.UploadError, Data: map[string]any{
		"id": in.UploadID, "user_id": in.UserID, "reason": reason,
	}})
}

// sniffKind detecta el tipo por la firma de los primeros bytes. Cierra el
// fichero antes de volver: en Windows un handle abierto bloquea a ffprobe.
func sniffKind(path string) (MediaKind, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return KindUnknown, "", fmt.Errorf("open: %w", err)
	}
	defer f.Close() //nolint:errcheck
	return DetectKind(io.LimitReader(f, SniffLength))
}

// claimFreeTarget devuelve dir/name o, si está ocupado, dir/name-N.ext con el
// primer N libre, y lo deja reservado para esta subida.
func (s *Service) claimFreeTarget(dir, name string) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 1000; i++ {
		candidate := filepath.Join(dir, name)
		if i > 0 {
			candidate = filepath.Join(dir, stem+"-"+strconv.Itoa(i)+ext)
		}
		if _, busy := s.claimed.LoadOrStore(candidate, struct{}{}); busy {
			continue
		}
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		}
		s.claimed.Delete(candidate)
	}
	return "", fmt.Errorf("could not find free slot for %q after 1000 attempts", name)
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
