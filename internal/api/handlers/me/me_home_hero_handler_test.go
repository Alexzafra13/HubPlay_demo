package me

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	librarymodel "hubplay/internal/library/model"
)

type heroRepo struct {
	homeRepo
	recent []librarymodel.HomeRecommendation
}

func (f heroRepo) RecentlyAdded(context.Context, string, time.Time, int) ([]librarymodel.HomeRecommendation, error) {
	return f.recent, nil
}
func (heroRepo) PopularWithOthers(context.Context, string, time.Time, int) ([]librarymodel.HomeRecommendation, error) {
	return nil, nil
}
func (heroRepo) Recommended(context.Context, string, int) ([]librarymodel.HomeRecommendation, error) {
	return nil, nil
}
func (heroRepo) TopRated(context.Context, string, int) ([]librarymodel.HomeRecommendation, error) {
	return nil, nil
}

type heroImages struct{ handlers.ImageRepository }

func (heroImages) GetPrimaryURLs(_ context.Context, ids []string) (map[string]map[string]librarymodel.PrimaryImageRef, error) {
	out := map[string]map[string]librarymodel.PrimaryImageRef{}
	for _, id := range ids {
		out[id] = map[string]librarymodel.PrimaryImageRef{}
		for _, kind := range []string{"primary", "backdrop", "logo"} {
			out[id][kind] = librarymodel.PrimaryImageRef{Path: "/" + id + "/" + kind}
		}
	}
	return out, nil
}

// El logo en inglés sobre un título en español era lo que se veía.
func TestHero_LogoSoloEnElIdiomaDelTitulo(t *testing.T) {
	h := NewHomeHandler(heroRepo{recent: []librarymodel.HomeRecommendation{
		{ID: "caballero", Type: "movie", Title: "El caballero oscuro", OriginalTitle: "The Dark Knight"},
		{ID: "alien", Type: "movie", Title: "Alien", OriginalTitle: "Alien"},
	}}, nil, nil, nil, heroImages{}, nil, slog.Default())
	req := httptest.NewRequest("GET", "/me/home/hero", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "ana"}))
	rec := httptest.NewRecorder()
	h.Hero(rec, req)

	var body struct {
		Data struct {
			Items []struct {
				ID, Title string
				Backdrop  string `json:"backdrop_url"`
				Logo      string `json:"logo_url"`
				Reason    struct{ Kind string }
			}
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Data.Items) != 2 {
		t.Fatalf("%d %s (%v)", rec.Code, rec.Body, err)
	}
	for _, it := range body.Data.Items {
		if it.Reason.Kind != "new" || it.Backdrop != "/"+it.ID+"/backdrop" {
			t.Errorf("%+v", it)
		}
		if want := it.ID == "alien"; (it.Logo != "") != want {
			t.Errorf("%s: logo = %q", it.Title, it.Logo)
		}
	}
}
