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
	// Health: último OK y último error (Admin → Fuentes).
	Health Health `json:"health"`
	// Kind: KindDebrid o KindTorrents ("" = enlaces normales o no se sabe).
	Kind string `json:"kind,omitempty"`
	// TorrentEngine: este servidor ve los torrents (torrent.enabled).
	TorrentEngine bool `json:"torrent_engine"`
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
	m     Manifest
	err   error
	at    time.Time
	retry time.Time // antes de esto no se vuelve a pedir
}

type Service struct {
	builtin []string
	store   Store
	fetch   Fetcher
	logger  *slog.Logger
	now     func() time.Time

	mu        sync.Mutex
	cache     map[string]cached
	health    map[string]*addonHealth // por manifest; ver health.go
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

	torrents    bool                  // hay motor BitTorrent (torrents.go)
	torrentFree func() (int64, error) // bytes libres donde baja el motor
	kinds       map[string]kindEntry  // qué da cada add-on, por su URL

	// ratelimit.go
	limits       map[string]*addonLimit
	streamsCache map[string]cachedStreams
	checkGap     time.Duration

	// languages.go
	langStore LangStore
	langs     []string
	wrongLang map[string]bool // clave → sin los idiomas elegidos (visto al prepararla)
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
		health:     map[string]*addonHealth{},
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
		kinds:      map[string]kindEntry{},

		limits:       map[string]*addonLimit{},
		streamsCache: map[string]cachedStreams{},
		checkGap:     checkGapDefault,
		wrongLang:    map[string]bool{},
		avail: availability{
			queue:   make(chan [2]string, 512),
			pending: map[string]bool{},
			known:   map[string]availEntry{},

			firstTitle:  map[string]string{},
			placeholder: map[string]bool{},
		},
	}
}

// manifest devuelve el manifest cacheado. Si falla se espera cada vez más
// para volver a pedirlo (30 s, 1 min, 5 min) y, si había uno bueno, se
// sigue usando: el add-on no desaparece por un corte de un rato.
func (s *Service) manifest(ctx context.Context, manifestURL string) (Manifest, *Client, error) {
	c, err := NewClient(manifestURL, s.fetch)
	if err != nil {
		return Manifest{}, nil, err
	}
	s.mu.Lock()
	hit, ok := s.cache[manifestURL]
	s.mu.Unlock()
	if ok && s.now().Before(hit.retry) {
		return hit.m, c, hit.err
	}
	m, err := c.Manifest(ctx)
	if ctx.Err() != nil {
		// Lo canceló quien preguntaba (recargar la web): no dice nada del
		// add-on. Recordarlo un minuto daba "sin responder" a todo, ~70
		// avisos en 2 min, y lo volvía a pedir a cada petición.
		return Manifest{}, c, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if err == nil {
		s.cache[manifestURL] = cached{m: m, at: now, retry: now.Add(manifestTTL)}
		s.noteOK(manifestURL)
		return m, c, nil
	}
	wait := backoff(s.noteFail(manifestURL, err))
	s.logger.Warn("addon sin responder", "error", err, "motivo", failReason(err), "reintento_en", wait) // el error ya cita el host
	if ok && hit.err == nil {
		s.cache[manifestURL] = cached{m: hit.m, at: hit.at, retry: now.Add(wait)}
		return hit.m, c, nil
	}
	s.cache[manifestURL] = cached{err: err, at: now, retry: now.Add(wait)}
	return Manifest{}, c, err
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
	s.mu.Lock()
	engine := s.torrents
	s.mu.Unlock()
	out := make([]Source, len(urls))
	var wg sync.WaitGroup
	for i, u := range urls {
		src := Source{ManifestURL: u, Builtin: i < len(s.builtin), Resources: []string{}, TorrentEngine: engine}
		m, c, err := s.manifest(ctx, u)
		s.mu.Lock()
		src.Health = s.healthSnapshot(u)
		s.mu.Unlock()
		if err != nil {
			src.Error = err.Error()
		} else {
			src.Name = m.Name
			for _, r := range m.Resources {
				src.Resources = append(src.Resources, r.Name)
			}
		}
		out[i] = src
		if err == nil {
			// A la vez: lo que no se sabe aún cuesta una petición al add-on.
			wg.Go(func() { out[i].Kind = s.kind(ctx, Addon{ManifestURL: u, Manifest: m, Client: c}) })
		}
	}
	wg.Wait()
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
	// Se sabe ya si da solo torrents: el admin se entera al pegarla.
	_, c, _ := s.manifest(ctx, manifestURL)
	src.Kind = s.kind(ctx, Addon{ManifestURL: manifestURL, Manifest: m, Client: c})
	s.mu.Lock()
	src.TorrentEngine = s.torrents
	s.mu.Unlock()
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
	out, _, err := s.addonsReport(ctx)
	return out, err
}

// addonsReport: como Addons, y los que no dieron el manifest (y por qué).
func (s *Service) addonsReport(ctx context.Context) ([]Addon, []FailedAddon, error) {
	urls, err := s.urls(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := make([]Addon, 0, len(urls))
	failed := []FailedAddon{}
	for _, u := range urls {
		m, c, err := s.manifest(ctx, u)
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil {
			failed = append(failed, FailedAddon{Addon: addonLabel(u, m), Reason: failReason(err)})
			continue
		}
		out = append(out, Addon{ManifestURL: u, Manifest: m, Client: c})
	}
	return out, failed, nil
}
