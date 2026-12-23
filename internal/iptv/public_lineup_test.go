package iptv

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

type playlists map[string]string

func (p playlists) RoundTrip(r *http.Request) (*http.Response, error) {
	body, ok := p[r.URL.String()]
	if !ok {
		return nil, fmt.Errorf("URL inesperada: %s", r.URL)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func m3u(entries ...string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i, e := range entries {
		number, name, ok := strings.Cut(e, "|")
		if !ok {
			number, name = "", e
		}
		fmt.Fprintf(&b, "#EXTINF:-1 tvg-chno=%q group-title=\"Cine\",%s\nhttp://s/%d-%s.m3u8\n", number, name, i, normalizeMatchKey(name))
	}
	return b.String()
}

func everything(string) bool { return true }

// spanishLineup instala TDTChannels, Pluto TV y Samsung TV Plus a la vez.
func spanishLineup(t *testing.T) (*Service, *db.Repositories) {
	t.Helper()
	es, _ := FindCountry("es")
	repos := db.NewRepositories(testutil.Driver(), testutil.NewTestDB(t))
	svc := NewService(repos.Channels, repos.EPGPrograms, repos.Libraries,
		repos.ChannelFavorites, repos.ChannelOrder, repos.LibraryChannelOrder, repos.LibraryEPGSources, repos.ChannelOverrides, repos.ChannelLogoOverrides,
		repos.ChannelWatchHistory, slog.New(slog.DiscardHandler))
	t.Cleanup(svc.Shutdown)
	lists := playlists{}
	svc.httpClient = &http.Client{Transport: lists}
	ctx, now := context.Background(), time.Now()
	if err := repos.Users.Create(ctx, &authmodel.User{ID: "u", Username: "u", DisplayName: "u", PasswordHash: "x", Role: "user", IsActive: true, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for id, list := range map[string]string{
		"tdtchannels":   m3u("BOM Cine", "Real Madrid TV", "24h", "La 2", "La 1"),
		"plutotv":       m3u("149|Al salir de clase", "2|Realmadrid TV", "353|Bob Esponja", "10|El Comisario", "10|Embrujadas", "11|NCIS"),
		"samsungtvplus": m3u("4803|Bob Esponja", "4637|Real Madrid TV", "4235|RTVE La Promesa"),
	} {
		source, _ := es.FindSource(id)
		lists[source.M3UURL] = list
		if err := repos.Libraries.Create(ctx, &librarymodel.Library{ID: id, Name: id, ContentType: "livetv", M3UURL: source.M3UURL, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RefreshM3U(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	return svc, repos
}

func lineup(t *testing.T, svc *Service, libraryID string, canSee func(string) bool) []string {
	t.Helper()
	ctx := context.Background()
	channels, err := svc.GetChannelsForUser(ctx, libraryID, "u", true)
	if err != nil {
		t.Fatal(err)
	}
	channels, err = svc.WithoutRepeated(ctx, libraryID, "u", canSee, channels)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, ch := range channels {
		out = append(out, fmt.Sprintf("%d %s", ch.Number, ch.Name))
	}
	return out
}

func wantLineup(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n tengo  %q\n quería %q", what, got, want)
	}
}

func channelID(t *testing.T, repos *db.Repositories, libraryID, name string) string {
	t.Helper()
	channels, err := repos.Channels.ListByLibrary(context.Background(), libraryID, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range channels {
		if ch.Name == name {
			return ch.ID
		}
	}
	t.Fatalf("%s sin %q", libraryID, name)
	return ""
}

func TestPublicLineup_NumerosSinChoquesYSinRepetidos(t *testing.T) {
	svc, _ := spanishLineup(t)
	wantLineup(t, "TDT", lineup(t, svc, "tdtchannels", everything),
		"1 La 1", "2 La 2", "8 24h", "26 Real Madrid TV", "27 BOM Cine")
	wantLineup(t, "Pluto", lineup(t, svc, "plutotv", everything),
		"1010 El Comisario", "1011 NCIS", "1012 Embrujadas", "1149 Al salir de clase", "1353 Bob Esponja")
	wantLineup(t, "Samsung", lineup(t, svc, "samsungtvplus", everything), "4235 RTVE La Promesa")
}

func TestPublicLineup_ElRepetidoVuelve(t *testing.T) {
	ctx := context.Background()
	all := []string{"4235 RTVE La Promesa", "4637 Real Madrid TV", "4803 Bob Esponja"}

	t.Run("sin acceso a las otras listas", func(t *testing.T) {
		svc, _ := spanishLineup(t)
		wantLineup(t, "Samsung", lineup(t, svc, "samsungtvplus", func(id string) bool { return id == "samsungtvplus" }), all...)
	})
	t.Run("al quitar las otras listas", func(t *testing.T) {
		svc, repos := spanishLineup(t)
		for _, id := range []string{"tdtchannels", "plutotv"} {
			if err := repos.Libraries.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
		}
		wantLineup(t, "Samsung", lineup(t, svc, "samsungtvplus", everything), all...)
	})
	t.Run("si el de la otra lista falla o lo oculta el admin", func(t *testing.T) {
		svc, repos := spanishLineup(t)
		for range db.UnhealthyThreshold {
			svc.RecordProbeFailure(ctx, channelID(t, repos, "plutotv", "Bob Esponja"), fmt.Errorf("caído"))
		}
		for id, name := range map[string]string{"tdtchannels": "Real Madrid TV", "plutotv": "Realmadrid TV"} {
			if err := svc.SetLibraryChannelVisibility(ctx, id, channelID(t, repos, id, name), true); err != nil {
				t.Fatal(err)
			}
		}
		wantLineup(t, "Samsung", lineup(t, svc, "samsungtvplus", everything), all...)
	})
	t.Run("si es favorito", func(t *testing.T) {
		svc, repos := spanishLineup(t)
		if err := svc.AddFavorite(ctx, "u", channelID(t, repos, "samsungtvplus", "Bob Esponja")); err != nil {
			t.Fatal(err)
		}
		wantLineup(t, "Samsung", lineup(t, svc, "samsungtvplus", everything), "4235 RTVE La Promesa", "4803 Bob Esponja")
	})
}

// Ocultar un canal no debe hacer que salga el mismo desde otra lista.
func TestPublicLineup_LoQueOcultaElUsuarioNoVuelvePorOtraLista(t *testing.T) {
	svc, repos := spanishLineup(t)
	if err := svc.SetChannelVisibility(context.Background(), "u", channelID(t, repos, "plutotv", "Bob Esponja"), true); err != nil {
		t.Fatal(err)
	}
	wantLineup(t, "Samsung", lineup(t, svc, "samsungtvplus", everything), "4235 RTVE La Promesa")
}

// Al ordenar a mano las posiciones empiezan en el 1: sin su tramo volvían a
// chocar con los números de la TDT.
func TestPublicLineup_OrdenAManoDentroDeSuTramo(t *testing.T) {
	svc, repos := spanishLineup(t)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"Bob Esponja", "El Comisario", "Al salir de clase", "Embrujadas", "NCIS"} {
		ids = append(ids, channelID(t, repos, "plutotv", name))
	}
	want := []string{"1001 Bob Esponja", "1002 El Comisario", "1003 Al salir de clase", "1004 Embrujadas", "1005 NCIS"}
	if err := svc.ReplaceLibraryChannelOrder(ctx, "plutotv", ids, nil); err != nil {
		t.Fatal(err)
	}
	wantLineup(t, "orden del admin", lineup(t, svc, "plutotv", everything), want...)
	// Y se conserva al actualizar la lista.
	if _, err := svc.RefreshM3U(ctx, "plutotv"); err != nil {
		t.Fatal(err)
	}
	wantLineup(t, "tras actualizar", lineup(t, svc, "plutotv", everything), want...)
}

func TestSortLiveTVLibraries(t *testing.T) {
	es, _ := FindCountry("es")
	url := func(id string) string { s, _ := es.FindSource(id); return s.M3UURL }
	libs := []*librarymodel.Library{
		{Name: "Francia", ContentType: "livetv", M3UURL: "https://iptv-org.github.io/iptv/countries/fr.m3u"},
		{Name: "Mi lista", ContentType: "livetv", M3UURL: "http://mia/tv.m3u"},
		{Name: "Películas", ContentType: "movies"},
		{Name: "Pluto", ContentType: "livetv", M3UURL: url("plutotv")},
		{Name: "Samsung", ContentType: "livetv", M3UURL: url("samsungtvplus")},
		{Name: "Series", ContentType: "shows"},
		{Name: "TDT", ContentType: "livetv", M3UURL: url("tdtchannels")},
	}
	SortLiveTVLibraries(libs)
	var got []string
	for _, l := range libs {
		got = append(got, l.Name)
	}
	wantLineup(t, "bibliotecas", got, "TDT", "Francia", "Películas", "Mi lista", "Pluto", "Series", "Samsung")
}

// Los números de TDTChannels se los ponemos nosotros: una guía que llame "27"
// a un canal habla de otro.
func TestPublicLineup_SusNumerosNoCasanConLaGuia(t *testing.T) {
	svc, _ := spanishLineup(t)
	targets, err := svc.guideTargets(context.Background(), "tdtchannels")
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range targets.indexes {
		if found := matchChannel("otro", []string{"27"}, index); len(found) > 0 {
			t.Errorf("el 27 de la guía casó con %v", found)
		}
	}
}

// Una lista desactivada no sale en ninguna parte ni se refresca, y al
// activarla vuelve como estaba.
func TestPublicLineup_ListaDesactivada(t *testing.T) {
	svc, repos := spanishLineup(t)
	ctx := context.Background()
	id := channelID(t, repos, "tdtchannels", "24h")
	if err := repos.Libraries.GrantAccess(ctx, "u", "tdtchannels"); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddFavorite(ctx, "u", id); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RecordWatch(ctx, "u", id); err != nil {
		t.Fatal(err)
	}
	if err := repos.IPTVSchedules.EnableDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	check := func(when string, shown bool) {
		t.Helper()
		favorites, err := svc.ListFavoriteChannels(ctx, "u")
		if err != nil {
			t.Fatal(err)
		}
		recent, _, err := svc.ListContinueWatching(ctx, "u", 10, nil)
		if err != nil {
			t.Fatal(err)
		}
		live, err := repos.Home.LiveNow(ctx, "u", 30)
		if err != nil {
			t.Fatal(err)
		}
		jobs, err := repos.IPTVSchedules.ListDue(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		due := slices.ContainsFunc(jobs, func(j *iptvmodel.IPTVScheduledJob) bool { return j.LibraryID == "tdtchannels" })
		if (len(favorites) == 1) != shown || (len(recent) == 1) != shown || (len(live) > 0) != shown || due != shown {
			t.Errorf("%s: favoritos %d, seguir viendo %d, Inicio %d, se refresca %v", when, len(favorites), len(recent), len(live), due)
		}
	}
	set := func(disabled bool) {
		t.Helper()
		lib, err := repos.Libraries.GetByID(ctx, "tdtchannels")
		if err != nil {
			t.Fatal(err)
		}
		lib.Disabled = disabled
		if err := repos.Libraries.Update(ctx, lib); err != nil {
			t.Fatal(err)
		}
	}
	check("activa", true)
	set(true)
	check("desactivada", false)
	wantLineup(t, "Pluto enseña el que tapaba la TDT", lineup(t, svc, "plutotv", everything)[:1], "1002 Realmadrid TV")
	set(false)
	check("activada otra vez", true)
}
