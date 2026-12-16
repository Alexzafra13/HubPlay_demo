package addons

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/domain"
	"hubplay/internal/imaging"
)

// Store: las fuentes que el admin añade desde Ajustes.
type Store interface {
	List(ctx context.Context) ([]db.StreamAddonRow, error)
	Insert(ctx context.Context, row db.StreamAddonRow) error
	Delete(ctx context.Context, manifestURL string) error
}

// Source: un add-on tal y como lo ve Ajustes. Builtin = viene del yaml
// y no se quita desde la UI.
type Source struct {
	ManifestURL string   `json:"manifest_url"`
	Name        string   `json:"name"`
	Resources   []string `json:"resources"`
	Builtin     bool     `json:"builtin"`
	// Error: el manifest no respondió en la última consulta.
	Error string `json:"error,omitempty"`
}

// Addon: un add-on con su manifest cargado, listo para pedirle cosas.
type Addon struct {
	ManifestURL string
	Manifest    Manifest
	Client      *Client
}

// manifestTTL: los manifests cambian con las versiones del add-on, no a
// cada petición; sin caché cada fila de Inicio haría un GET más.
const manifestTTL = 6 * time.Hour

type cached struct {
	m   Manifest
	err error
	at  time.Time
}

type Service struct {
	builtin []string
	store   Store
	fetch   Fetcher
	logger  *slog.Logger
	now     func() time.Time

	mu        sync.Mutex
	cache     map[string]cached
	catalogs  map[string]cachedCatalog
	images    map[string]string // clave → URL entregada
	badImages map[string]time.Time
	imageDir  string

	streams    map[string]knownStream // clave → fuente entregada por Streams
	sources    map[string]*HTTPSource
	hls        map[string]bool // claves que resultaron ser listas .m3u8
	badSources map[string]badSource
	hlsSecret  []byte       // firma las referencias de las listas HLS
	httpClient *http.Client // para leer las fuentes; los tests lo cambian

	avail availability // ¿tiene fuente? (availability.go)

	searchWait time.Duration // ver search.go
	searches   map[string]cachedCatalog
	searching  map[string]*searchRun
}

// imageDir: caché en disco de los pósters (ver images.go).
func NewService(builtin []string, store Store, fetch Fetcher, imageDir string, logger *slog.Logger) *Service {
	return &Service{
		builtin:    builtin,
		store:      store,
		fetch:      fetch,
		logger:     logger.With("module", "addons"),
		now:        time.Now,
		cache:      map[string]cached{},
		catalogs:   map[string]cachedCatalog{},
		images:     map[string]string{},
		badImages:  map[string]time.Time{},
		streams:    map[string]knownStream{},
		sources:    map[string]*HTTPSource{},
		hls:        map[string]bool{},
		badSources: map[string]badSource{},
		hlsSecret:  newSecret(),
		httpClient: streamClient(),
		imageDir:   imageDir,
		searchWait: searchWaitDefault,
		searches:   map[string]cachedCatalog{},
		searching:  map[string]*searchRun{},
		avail: availability{
			queue:   make(chan [2]string, 512),
			pending: map[string]bool{},
			now:     map[string]chan struct{}{},
			nowSem:  make(chan struct{}, availNowParallel),
			known:   map[string]availEntry{},

			firstTitle:  map[string]string{},
			placeholder: map[string]bool{},
		},
	}
}

// manifest devuelve el manifest cacheado; los fallos también se cachean
// un rato corto para no martillear un add-on caído.
func (s *Service) manifest(ctx context.Context, manifestURL string) (Manifest, *Client, error) {
	c, err := NewClient(manifestURL, s.fetch)
	if err != nil {
		return Manifest{}, nil, err
	}
	s.mu.Lock()
	hit, ok := s.cache[manifestURL]
	s.mu.Unlock()
	ttl := manifestTTL
	if hit.err != nil {
		ttl = time.Minute
	}
	if ok && s.now().Sub(hit.at) < ttl {
		return hit.m, c, hit.err
	}
	m, err := c.Manifest(ctx)
	s.mu.Lock()
	s.cache[manifestURL] = cached{m: m, err: err, at: s.now()}
	s.mu.Unlock()
	return m, c, err
}

func (s *Service) urls(ctx context.Context) ([]string, error) {
	rows, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := append([]string(nil), s.builtin...)
	for _, r := range rows {
		out = append(out, r.ManifestURL)
	}
	return out, nil
}

// Sources: lo que pinta Ajustes, primero las del yaml.
func (s *Service) Sources(ctx context.Context) ([]Source, error) {
	urls, err := s.urls(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(urls))
	for i, u := range urls {
		src := Source{ManifestURL: u, Builtin: i < len(s.builtin), Resources: []string{}}
		m, _, err := s.manifest(ctx, u)
		if err != nil {
			src.Error = err.Error()
		} else {
			src.Name = m.Name
			for _, r := range m.Resources {
				src.Resources = append(src.Resources, r.Name)
			}
		}
		out = append(out, src)
	}
	return out, nil
}

// Add valida la URL pidiendo el manifest: si no es un add-on no se
// guarda, así el admin se entera al pegarla y no al reproducir.
func (s *Service) Add(ctx context.Context, manifestURL string) (Source, error) {
	if _, err := BaseURL(manifestURL); err != nil {
		return Source{}, domain.NewInvalidInput("INVALID_MANIFEST_URL",
			"La URL debe ser http(s) y terminar en /manifest.json")
	}
	for _, b := range s.builtin {
		if b == manifestURL {
			return Source{}, domain.NewAlreadyExists("addon")
		}
	}
	s.mu.Lock()
	delete(s.cache, manifestURL) // al añadir se pide de verdad
	s.mu.Unlock()
	m, _, err := s.manifest(ctx, manifestURL)
	if errors.Is(err, imaging.ErrUnsafeURL) {
		return Source{}, domain.NewInvalidInput("ADDON_PRIVATE_URL",
			"La URL apunta a la red local o a una dirección no permitida")
	}
	if err != nil {
		return Source{}, domain.NewInvalidInput("ADDON_UNREACHABLE",
			"No se pudo leer el manifest: "+err.Error())
	}
	if err := s.store.Insert(ctx, db.StreamAddonRow{ManifestURL: manifestURL, Name: m.Name}); err != nil {
		if errors.Is(err, db.ErrStreamAddonExists) {
			return Source{}, domain.NewAlreadyExists("addon")
		}
		return Source{}, err
	}
	src := Source{ManifestURL: manifestURL, Name: m.Name, Resources: []string{}}
	for _, r := range m.Resources {
		src.Resources = append(src.Resources, r.Name)
	}
	s.logger.Info("addon añadido", "name", m.Name, "id", m.ID)
	return src, nil
}

// Remove: las del yaml se quitan editando el yaml.
func (s *Service) Remove(ctx context.Context, manifestURL string) error {
	for _, b := range s.builtin {
		if b == manifestURL {
			return domain.NewForbidden("Este add-on viene del fichero de configuración")
		}
	}
	return s.store.Delete(ctx, manifestURL)
}

// Addons: los que responden, en orden (yaml primero, luego por alta).
// Uno caído se salta: el resto de fuentes sigue sirviendo.
func (s *Service) Addons(ctx context.Context) ([]Addon, error) {
	urls, err := s.urls(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Addon, 0, len(urls))
	for _, u := range urls {
		m, c, err := s.manifest(ctx, u)
		if err != nil {
			s.logger.Warn("addon sin responder", "error", err) // el error ya cita el host
			continue
		}
		out = append(out, Addon{ManifestURL: u, Manifest: m, Client: c})
	}
	return out, nil
}
