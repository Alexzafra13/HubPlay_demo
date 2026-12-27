package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// Los episodios salen de la respuesta de su temporada: una petición, no una
// por episodio, también al actualizar metadatos.
func TestGetEpisodeMetadata_UnaPeticionPorTemporada(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/tv/84958/season/1" {
			t.Errorf("pidió %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":1,"name":"Temporada 1","episodes":[
			{"id":10,"episode_number":1,"name":"Glorioso propósito","still_path":"/a.jpg","runtime":51,"air_date":"2021-06-09","vote_average":8},
			{"id":11,"episode_number":2,"name":"La variante"}]}`))
	}))
	defer srv.Close()
	tr := newCachingTransport(srv.Client().Transport, 0, 0)
	// Un segundo por delante: el reloj de Windows va a saltos.
	tr.now = func() time.Time { return time.Now().Add(time.Second) }
	p := &TMDbProvider{client: &http.Client{Transport: tr}, baseURL: srv.URL, lang: "es-ES"}

	ctx := WithFresh(context.Background())
	if s, err := p.GetSeasonMetadata(ctx, "84958", 1); err != nil || s.EpisodeCount != 2 {
		t.Fatalf("%+v %v", s, err)
	}
	e, err := p.GetEpisodeMetadata(WithFresh(ctx), "84958", 1, 1)
	if err != nil || e == nil || e.Title != "Glorioso propósito" || e.RuntimeMinutes != 51 || e.PremiereDate == nil || e.Rating == nil || e.StillURL == "" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err := p.GetEpisodeMetadata(ctx, "84958", 1, 3); err != nil || e != nil {
		t.Errorf("uno que no existe: %+v %v", e, err)
	}
	if calls != 1 {
		t.Errorf("%d peticiones, quiero 1", calls)
	}
}

func TestAltTitles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"alternative_titles":{"titles":[{"title":"Duro de matar"}]},
			"translations":{"translations":[{"data":{"title":"Jungla de cristal"}},{"data":{"title":""}},{"data":{"name":"De serie"}}]}}`))
	}))
	defer srv.Close()
	p := &TMDbProvider{client: srv.Client(), baseURL: srv.URL}
	got, err := p.AltTitles(context.Background(), "562", ItemMovie)
	if want := []string{"Duro de matar", "Jungla de cristal", "De serie"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%v %v, quiero %v", got, err, want)
	}
}

// El Manager busca esta capacidad por interfaz: si TMDb la pierde, compila
// igual y "Más como esto" sale vacío.
func TestGetRecommendations(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/84958/recommendations" {
			t.Errorf("pidió %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"results":[{"id":1,"name":"Ojo de Halcón","first_air_date":"2021-11-24","poster_path":"/h.jpg"},{"id":2,"name":"Otra"}]}`))
	}))
	defer srv.Close()
	var p MetadataProvider = &TMDbProvider{client: srv.Client(), baseURL: srv.URL}
	rp, ok := p.(RecommendationsProvider)
	if !ok {
		t.Fatal("TMDb ya no da recomendaciones")
	}
	got, err := rp.GetRecommendations(context.Background(), "84958", ItemSeries, 1)
	if err != nil || len(got) != 1 || got[0].Title != "Ojo de Halcón" || got[0].Year != 2021 {
		t.Errorf("%+v %v", got, err)
	}
}
