package torrentstream

import (
	"context"
	"log/slog"
	"sync"
)

// SwitchStore: dónde se recuerda el interruptor (app_settings).
type SwitchStore interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
}

// switchKey: la fila de app_settings con el interruptor; uploadKey, la de
// la subida mientras se baja.
const (
	switchKey = "addons.torrents"
	uploadKey = "addons.torrent_upload"
)

// Subida mientras se baja (al acabar no se sube nada): mínima comparte
// casi nada; con más, los pares envían más (BitTorrent premia al que sube).
const (
	UploadLow       = "low"       // 64 KiB/s
	UploadMedium    = "medium"    // 1 MiB/s
	UploadUnlimited = "unlimited" // sin límite
)

func uploadBytes(mode string) int64 {
	switch mode {
	case UploadMedium:
		return 1 << 20
	case UploadUnlimited:
		return -1
	}
	return defaultUploadLimit
}

// ValidUpload: un modo de subida conocido.
func ValidUpload(mode string) bool {
	return mode == UploadLow || mode == UploadMedium || mode == UploadUnlimited
}

// SwitchConfig: ver NewSwitch.
type SwitchConfig struct {
	Options Options
	// Fixed: el motor de torrent.enabled en el yaml. Con él el interruptor
	// queda encendido y no se apaga desde el panel: dos clientes BitTorrent
	// se pelearían por el puerto.
	Fixed *Manager
	Store SwitchStore
	// OnChange: avisa al encender o apagar (los add-ons ofrecen o no sus
	// torrents).
	OnChange func(on bool)
	Logger   *slog.Logger
}

// Switch: el motor que el admin enciende desde Admin → Fuentes, sin tocar
// el yaml ni reiniciar.
type Switch struct {
	cfg    SwitchConfig
	mu     sync.Mutex
	m      *Manager
	upload string // UploadLow… (vacío = mínima)
}

// SwitchState: lo que pinta el panel.
type SwitchState struct {
	Enabled bool `json:"enabled"`
	// Locked: encendido desde el yaml; no se cambia aquí.
	Locked bool `json:"locked"`
	// Upload: la subida mientras se baja (UploadLow…).
	Upload string `json:"upload"`
	// Net: puerto y si llegan conexiones de fuera (solo encendido).
	Net *NetState `json:"net,omitempty"`
}

func NewSwitch(cfg SwitchConfig) *Switch {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	cfg.Options.Enabled = true
	s := &Switch{cfg: cfg, m: cfg.Fixed}
	if cfg.Fixed != nil && cfg.OnChange != nil {
		cfg.OnChange(true)
	}
	return s
}

// Restore enciende el motor si se dejó encendido.
func (s *Switch) Restore(ctx context.Context) error {
	if s.cfg.Fixed != nil || s.cfg.Store == nil {
		return nil
	}
	if v, _ := s.cfg.Store.Get(ctx, uploadKey); ValidUpload(v) {
		s.mu.Lock()
		s.upload = v
		s.mu.Unlock()
	}
	// Sin fila (o sin poder leerla): apagado, como viene.
	if v, _ := s.cfg.Store.Get(ctx, switchKey); v != "true" {
		return nil
	}
	return s.set(true)
}

// Manager: el motor encendido, o nil.
func (s *Switch) Manager() *Manager {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m
}

func (s *Switch) State() SwitchState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := SwitchState{Enabled: s.m != nil, Locked: s.cfg.Fixed != nil, Upload: s.upload}
	if st.Upload == "" {
		st.Upload = UploadLow
	}
	if s.m != nil {
		n := s.m.NetState()
		st.Net = &n
	}
	return st
}

// SetUpload cambia la subida mientras se baja, ya y para lo siguiente.
func (s *Switch) SetUpload(ctx context.Context, mode string) error {
	s.mu.Lock()
	s.upload = mode
	if s.m != nil {
		s.m.SetUploadLimit(uploadBytes(mode))
	}
	s.mu.Unlock()
	if s.cfg.Store == nil {
		return nil
	}
	return s.cfg.Store.Set(ctx, uploadKey, mode)
}

// Set enciende o apaga el motor y lo recuerda. Apagar corta lo que se
// esté viendo por torrent.
func (s *Switch) Set(ctx context.Context, on bool) error {
	if s.cfg.Fixed != nil {
		return nil
	}
	if err := s.set(on); err != nil {
		return err
	}
	if s.cfg.Store == nil {
		return nil
	}
	v := "false"
	if on {
		v = "true"
	}
	return s.cfg.Store.Set(ctx, switchKey, v)
}

func (s *Switch) set(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on == (s.m != nil) {
		return nil
	}
	if on {
		opts := s.cfg.Options
		opts.UploadLimit = uploadBytes(s.upload)
		m, err := New(opts, s.cfg.Logger)
		if err != nil {
			return err
		}
		s.m = m
		s.cfg.Logger.Info("torrentstream: motor encendido desde el panel")
	} else {
		if err := s.m.Close(); err != nil {
			s.cfg.Logger.Warn("torrentstream: al apagar", "error", err)
		}
		s.m = nil
		s.cfg.Logger.Info("torrentstream: motor apagado desde el panel")
	}
	if s.cfg.OnChange != nil {
		s.cfg.OnChange(on)
	}
	return nil
}

// Close apaga el motor del panel al cerrar el servidor (el del yaml lo
// cierra su dueño).
func (s *Switch) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil || s.cfg.Fixed != nil {
		return nil
	}
	err := s.m.Close()
	s.m = nil
	return err
}
