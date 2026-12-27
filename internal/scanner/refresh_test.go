package scanner

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hubplay/internal/db"
	"hubplay/internal/imaging"
	"hubplay/internal/imaging/pathmap"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/provider"
)

// fakeTMDb responde a todo con lo que tenga puesto; down simula que TMDb
// no contesta.
type fakeTMDb struct {
	stubProvider
	down   bool
	search map[string]string                  // título buscado → id
	meta   map[string]provider.MetadataResult // id → ficha
	art    map[string][]provider.ImageResult  // id → imágenes
}

var errDown = errors.New("tmdb: status 503")

func (p *fakeTMDb) SearchMetadata(_ context.Context, q provider.SearchQuery) ([]provider.SearchResult, error) {
	if p.down {
		return nil, errDown
	}
	if id, ok := p.search[q.Title]; ok {
		return []provider.SearchResult{{ExternalID: id, Title: q.Title, Year: q.Year}}, nil
	}
	return nil, nil
}

func (p *fakeTMDb) FetchMetadata(_ context.Context, id string, _ provider.ItemType) (*provider.MetadataResult, error) {
	m, ok := p.meta[id]
	if p.down || !ok {
		return nil, errDown
	}
	m.ExternalIDs = map[string]string{"tmdb": id}
	return &m, nil
}

func (p *fakeTMDb) FetchImages(_ context.Context, ids map[string]string, _ provider.ItemType) ([]provider.ImageResult, error) {
	if p.down {
		return nil, errDown
	}
	return p.art[ids["tmdb"]], nil
}

func (p *fakeTMDb) FetchEpisodeMetadata(ctx context.Context, show string, season, ep int) (*provider.EpisodeMetadataResult, error) {
	if p.down {
		return nil, errDown
	}
	return p.stubProvider.FetchEpisodeMetadata(ctx, show, season, ep)
}

type artworkRig struct {
	*Scanner
	items *db.ItemRepository
	tmdb  *fakeTMDb
	url   string // servidor de imágenes; cada ruta da una distinta
}

func newArtworkRig(t *testing.T) *artworkRig {
	t.Helper()
	prev := imaging.BlockedIP
	imaging.BlockedIP = func(ip net.IP) bool { return !ip.IsLoopback() && prev(ip) }
	t.Cleanup(func() { imaging.BlockedIP = prev })
	png := makeTinyPNG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(append(png[:len(png):len(png)], r.URL.Path...))
	}))
	t.Cleanup(srv.Close)

	s, items, _ := newTestScanner(t)
	s.imageDir = t.TempDir()
	s.pathmap = pathmap.New(s.imageDir)
	p := &fakeTMDb{}
	s.providers = p
	return &artworkRig{Scanner: s, items: items, tmdb: p, url: srv.URL}
}

func (r *artworkRig) add(t *testing.T, it librarymodel.Item) {
	t.Helper()
	it.LibraryID, it.IsAvailable = "lib-test", true
	it.AddedAt, it.UpdatedAt = time.Now(), time.Now()
	if err := r.items.Create(context.Background(), &it); err != nil {
		t.Fatal(err)
	}
}

func (r *artworkRig) addImage(t *testing.T, itemID, kind string, locked bool) (id, file string) {
	t.Helper()
	ctx := context.Background()
	r.storeImage(ctx, itemID, provider.ImageResult{Type: kind, URL: r.url + "/old-" + kind + ".png", Source: "tmdb"})
	for _, img := range r.imagesOf(t, itemID) {
		if img.Type == kind {
			if err := r.images.SetLocked(ctx, img.ID, locked); err != nil {
				t.Fatal(err)
			}
			path, err := r.pathmap.Read(img.ID)
			if err != nil {
				t.Fatal(err)
			}
			return img.ID, path
		}
	}
	t.Fatalf("no se guardó %s", kind)
	return "", ""
}

func (r *artworkRig) imagesOf(t *testing.T, itemID string) map[string]*librarymodel.Image {
	t.Helper()
	list, err := r.images.ListByItem(context.Background(), itemID)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]*librarymodel.Image)
	for _, img := range list {
		if out[img.Type] != nil {
			t.Errorf("%s: dos imágenes de tipo %s", itemID, img.Type)
		}
		out[img.Type] = img
	}
	return out
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

// Con TMDb caído, "Actualizar metadatos" borraba carátulas y sinopsis y no
// traía nada a cambio.
func TestRefreshItemMetadata_ProviderDownKeepsEverything(t *testing.T) {
	r := newArtworkRig(t)
	ctx := context.Background()
	r.add(t, librarymodel.Item{ID: "m1", Type: "movie", Title: "Dune", Year: 2021, ContentRating: "12", Path: "/x/dune.mkv"})
	_, file := r.addImage(t, "m1", "primary", false)
	if err := r.metadata.Upsert(ctx, &librarymodel.Metadata{ItemID: "m1", Overview: "Arrakis"}); err != nil {
		t.Fatal(err)
	}

	r.tmdb.down = true
	if err := r.RefreshItemMetadata(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if err := r.RefreshMetadata(ctx, &librarymodel.Library{ID: "lib-test"}); err != nil {
		t.Fatal(err)
	}

	if r.imagesOf(t, "m1")["primary"] == nil || !exists(file) {
		t.Error("se perdió la carátula")
	}
	if m, _ := r.metadata.GetByItemID(ctx, "m1"); m == nil || m.Overview != "Arrakis" {
		t.Errorf("se perdió la sinopsis: %+v", m)
	}
}

// Actualizar cambia las imágenes por las nuevas, borra el fichero viejo y
// respeta la que se eligió a mano.
func TestRefreshItemMetadata_ReplacesImagesButNotLocked(t *testing.T) {
	r := newArtworkRig(t)
	ctx := context.Background()
	r.add(t, librarymodel.Item{ID: "m1", Type: "movie", Title: "Dune", Year: 2021, Path: "/x/Dune.mkv"})
	chosen, _ := r.addImage(t, "m1", "primary", true)
	oldBackdrop, oldFile := r.addImage(t, "m1", "backdrop", false)
	r.tmdb.search = map[string]string{"Dune": "1"}
	r.tmdb.meta = map[string]provider.MetadataResult{"1": {Title: "Dune", Year: 2021, ContentRating: "12"}}
	r.tmdb.art = map[string][]provider.ImageResult{"1": {
		{Type: "primary", URL: r.url + "/new-p.png"}, {Type: "backdrop", URL: r.url + "/new-b.png"},
	}}

	if err := r.RefreshItemMetadata(ctx, "m1"); err != nil {
		t.Fatal(err)
	}

	imgs := r.imagesOf(t, "m1")
	if imgs["primary"] == nil || imgs["primary"].ID != chosen {
		t.Errorf("la carátula elegida a mano se cambió: %+v", imgs["primary"])
	}
	if b := imgs["backdrop"]; b == nil || b.ID == oldBackdrop {
		t.Errorf("el fondo no se actualizó: %+v", b)
	}
	if exists(oldFile) {
		t.Error("el fichero del fondo viejo se quedó en disco")
	}
	// Otra vez con las mismas imágenes: siguen siendo las mismas, con su id.
	if err := r.RefreshItemMetadata(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	again := r.imagesOf(t, "m1")["backdrop"].ID
	if again != imgs["backdrop"].ID {
		t.Error("la misma imagen cambió de id: rompe las páginas abiertas")
	}
	if path, err := r.pathmap.Read(again); err != nil || !exists(path) {
		t.Errorf("fondo sin fichero tras actualizar dos veces: %q %v", path, err)
	}
}

// El póster llega con su miniatura hecha: la primera visita a la biblioteca
// las creaba todas a la vez.
func TestStoreImage_PosterConMiniatura(t *testing.T) {
	r := newArtworkRig(t)
	r.add(t, librarymodel.Item{ID: "m1", Type: "movie", Title: "Dune", Path: "/x/Dune.mkv"})
	id, _ := r.addImage(t, "m1", "primary", false)
	thumbs, _ := filepath.Glob(filepath.Join(r.imageDir, ".thumbnails", id+"_w480*"))
	if len(thumbs) != 1 {
		t.Errorf("miniaturas del póster: %v", thumbs)
	}
}

// Refrescar la biblioteca guardaba los items con los datos del listado, que
// no trae huella, edad ni estreno: los borraba, y el siguiente escaneo
// volvía a analizar todos los ficheros.
func TestRefreshMetadata_KeepsFieldsAndCoversEveryItem(t *testing.T) {
	r := newArtworkRig(t)
	ctx := context.Background()
	const n = 150 // más de una página del listado
	r.tmdb.search, r.tmdb.meta = map[string]string{}, map[string]provider.MetadataResult{}
	for i := range n {
		id, title := fmt.Sprintf("m%03d", i), fmt.Sprintf("Peli %03d", i)
		r.add(t, librarymodel.Item{ID: id, Type: "movie", Title: title, SortTitle: sortTitle(title), Year: 2000,
			Fingerprint: "fp-" + id, ContentRating: "12", Path: "/x/" + title + ".mkv"})
		r.tmdb.search[title] = id
		// El título nuevo ordena al revés: movía los items entre páginas.
		r.tmdb.meta[id] = provider.MetadataResult{Title: fmt.Sprintf("Film %03d", n-i), Year: 2000}
	}

	if err := r.RefreshMetadata(ctx, &librarymodel.Library{ID: "lib-test"}); err != nil {
		t.Fatal(err)
	}

	for i := range n {
		id := fmt.Sprintf("m%03d", i)
		it, err := r.items.GetByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if want := fmt.Sprintf("Film %03d", n-i); it.Title != want {
			t.Fatalf("%s: title = %q, want %q (se saltó)", id, it.Title, want)
		}
		if it.Fingerprint != "fp-"+id || it.ContentRating != "12" {
			t.Fatalf("%s: huella %q, edad %q: se borraron", id, it.Fingerprint, it.ContentRating)
		}
	}
}

// Identificar con otra película no deja nada de la anterior; el título
// ordena por el nuevo.
func TestIdentify_ForgetsPreviousMatch(t *testing.T) {
	r := newArtworkRig(t)
	ctx := context.Background()
	r.add(t, librarymodel.Item{ID: "m1", Type: "movie", Title: "Zeta", SortTitle: "zeta", ContentRating: "A", Path: "/x/z.mkv"})
	r.addImage(t, "m1", "logo", false)
	for prov, id := range map[string]string{"tmdb": "1", "imdb": "tt1"} {
		if err := r.externalIDs.Upsert(ctx, &librarymodel.ExternalID{ItemID: "m1", Provider: prov, ExternalID: id}); err != nil {
			t.Fatal(err)
		}
	}
	r.tmdb.meta = map[string]provider.MetadataResult{"2": {Title: "Águila roja", Year: 2011}}

	if err := r.IdentifyAndApply(ctx, "m1", "2"); err != nil {
		t.Fatal(err)
	}

	it, _ := r.items.GetByID(ctx, "m1")
	if it.Title != "Águila roja" || it.SortTitle != "aguila roja" {
		t.Errorf("título %q, orden %q", it.Title, it.SortTitle)
	}
	if it.ContentRating != "" {
		t.Errorf("edad de la película anterior: %q", it.ContentRating)
	}
	if imgs := r.imagesOf(t, "m1"); len(imgs) != 0 {
		t.Errorf("imágenes de la película anterior: %v", imgs)
	}
	if ext, err := r.externalIDs.GetByProvider(ctx, "m1", "imdb"); err == nil && ext != nil {
		t.Errorf("id de IMDb de la película anterior: %v", ext.ExternalID)
	}
}

// Al identificar una serie, sus episodios se quedaban con la captura y el
// título de la anterior: ya tenían imagen y no se volvían a pedir.
func TestIdentify_SeriesEpisodesAreFetchedAgain(t *testing.T) {
	r := newArtworkRig(t)
	ctx := context.Background()
	root := t.TempDir()
	createFileMkdir(t, filepath.Join(root, "Dark", "Season 01", "Dark.S01E01.mkv"), "x")
	lib := &librarymodel.Library{ID: "lib-test", ContentType: "shows", Paths: []string{root}}
	r.tmdb.search = map[string]string{"Dark": "1"}
	r.tmdb.meta = map[string]provider.MetadataResult{"1": {Title: "Dark (mala)"}, "2": {Title: "Dark"}}
	r.tmdb.episode = &provider.EpisodeMetadataResult{Title: "Equivocado", StillURL: r.url + "/bad.png"}
	if _, err := r.ScanLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}
	series, _, _ := r.items.List(ctx, librarymodel.ItemFilter{Type: "series"})

	r.tmdb.episode = &provider.EpisodeMetadataResult{Title: "Secretos", StillURL: r.url + "/good.png"}
	if err := r.IdentifyAndApply(ctx, series[0].ID, "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ScanLibrary(ctx, lib); err != nil {
		t.Fatal(err)
	}

	eps, _, _ := r.items.List(ctx, librarymodel.ItemFilter{Type: "episode"})
	if len(eps) != 1 || eps[0].Title != "Secretos" {
		t.Fatalf("episodios = %+v, want Secretos", eps)
	}
	if r.imagesOf(t, eps[0].ID)["backdrop"] == nil {
		t.Error("episodio sin captura")
	}
}
