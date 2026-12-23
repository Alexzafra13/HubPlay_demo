package iptv

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hubplay/internal/db"
	iptvmodel "hubplay/internal/iptv/model"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

func newSourceSvc(t *testing.T, lib *librarymodel.Library) (*Service, *db.Repositories) {
	t.Helper()
	repos := db.NewRepositories(testutil.Driver(), testutil.NewTestDB(t))
	lib.Name, lib.ContentType, lib.ScanMode = "TV", "livetv", "manual"
	lib.CreatedAt, lib.UpdatedAt = time.Now(), time.Now()
	if err := repos.Libraries.Create(context.Background(), lib); err != nil {
		t.Fatal(err)
	}
	svc := NewService(repos.Channels, repos.EPGPrograms, repos.Libraries,
		repos.ChannelFavorites, repos.ChannelOrder, repos.LibraryChannelOrder, repos.LibraryEPGSources,
		repos.ChannelOverrides, repos.ChannelLogoOverrides, repos.ChannelWatchHistory,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(svc.Shutdown)
	return svc, repos
}

// xtreamPanel imita un panel: mezcla números y textos en los mismos campos,
// como hacen los de verdad.
func xtreamPanel(t *testing.T, userInfo string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("username") != "pepe" || q.Get("password") != "cl/ave" {
			fmt.Fprint(w, `{"user_info":{"auth":0}}`)
			return
		}
		switch r.URL.Path + "?" + q.Get("action") {
		case "/player_api.php?":
			fmt.Fprintf(w, `{"user_info":%s}`, userInfo)
		case "/player_api.php?get_live_categories":
			fmt.Fprint(w, `[{"category_id":"7","category_name":"Movies 24h"},{"category_id":9,"category_name":"XXX"}]`)
		case "/player_api.php?get_live_streams":
			fmt.Fprint(w, `[
				{"num":1,"name":"La 1","stream_id":101,"stream_icon":"http://x/1.png","epg_channel_id":"La1.es","category_id":7},
				{"num":"2","name":"Cine","stream_id":"102","stream_icon":null,"epg_channel_id":null,"category_id":"7"},
				{"num":3,"name":"Adultos","stream_id":103,"category_id":"9"}]`)
		case "/get.php?":
			fmt.Fprintf(w, "#EXTM3U url-tvg=\"http://x/xmltv.php?password=cl\"\n#EXTINF:-1 group-title=\"ES\",%s\nhttp://x/live/a/b/1.m3u8\n", q.Get("type"))
		case "/xmltv.php?":
			start := time.Now().UTC().Format("20060102150405 +0000")
			stop := time.Now().Add(time.Hour).UTC().Format("20060102150405 +0000")
			fmt.Fprintf(w, `<tv><channel id="La1.es"><display-name>La 1</display-name></channel><programme start="%s" stop="%s" channel="La1.es"><title>Telediario</title></programme></tv>`, start, stop)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func xtreamLib(base string) *librarymodel.Library {
	return &librarymodel.Library{
		ID: "x", SourceType: librarymodel.SourceXtream, SourceURL: base,
		SourceUsername: "pepe", SourcePassword: "cl/ave", XtreamFormat: librarymodel.XtreamAPI,
	}
}

func TestXtream_ImportaCanalesYGuia(t *testing.T) {
	srv := xtreamPanel(t, `{"auth":1,"status":"Active","allowed_output_formats":["m3u8","ts"]}`)
	svc, repos := newSourceSvc(t, xtreamLib(srv.URL))
	ctx := context.Background()

	n, err := svc.RefreshM3U(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("canales = %d, want 2 (sin el de adultos)", n)
	}
	chs, err := repos.Channels.ListByLibrary(ctx, "x", false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]*iptvmodel.Channel{}
	for _, c := range chs {
		got[c.Name] = c
	}
	la1 := got["La 1"]
	if la1 == nil || la1.StreamURL != srv.URL+"/live/pepe/cl%2Fave/101.m3u8" || la1.TvgID != "La1.es" ||
		la1.GroupName != "Movies 24h" || la1.Number != 1 {
		t.Errorf("La 1 = %+v", la1)
	}
	if got["Cine"] == nil || got["Cine"].Number != 2 {
		t.Errorf("Cine = %+v", got["Cine"])
	}

	// La guía de la cuenta se usa sola y su URL (con la clave) no se guarda.
	if progs, err := svc.refreshEPGWhenFree(ctx, "x"); err != nil || progs != 1 {
		t.Errorf("guía = %d, %v; want 1 programa", progs, err)
	}
	lib, _ := repos.Libraries.GetByID(ctx, "x")
	if lib.EPGURL != "" {
		t.Errorf("epg_url guardada: %q", lib.EPGURL)
	}
}

func TestXtream_SinHLSUsaTS(t *testing.T) {
	srv := xtreamPanel(t, `{"auth":"1","allowed_output_formats":["ts"]}`)
	svc, _ := newSourceSvc(t, xtreamLib(srv.URL))
	chs, err := svc.fetchXtream(context.Background(), xtreamLib(srv.URL))
	if err != nil || !strings.HasSuffix(chs[0].StreamURL, "/101.ts") {
		t.Fatalf("chs = %+v, err = %v", chs, err)
	}
}

func TestXtream_M3UPlus(t *testing.T) {
	srv := xtreamPanel(t, `{}`)
	lib := xtreamLib(srv.URL)
	lib.XtreamFormat = librarymodel.XtreamM3UPlus
	svc, repos := newSourceSvc(t, lib)
	ctx := context.Background()
	if n, err := svc.RefreshM3U(ctx, "x"); err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	chs, _ := repos.Channels.ListByLibrary(ctx, "x", false)
	if chs[0].Name != "m3u_plus" {
		t.Errorf("canal = %q", chs[0].Name)
	}
	// La lista anuncia la guía con la clave dentro: tampoco se guarda.
	if saved, _ := repos.Libraries.GetByID(ctx, "x"); saved.EPGURL != "" {
		t.Errorf("epg_url guardada: %q", saved.EPGURL)
	}
}

func TestPreflightSource_Xtream(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		info string
		pass string
		want PreflightStatus
		msg  string
	}{
		"activa":          {`{"auth":1,"status":"Active","exp_date":"1893456000","max_connections":"2"}`, "cl/ave", PreflightOK, "Conexiones a la vez: 2"},
		"clave guardada":  {`{"auth":1,"status":"Active"}`, "", PreflightOK, "Cuenta activa"},
		"clave mala":      {`{"auth":1}`, "otra", PreflightAuth, "contraseña incorrectos"},
		"cuenta caducada": {`{"auth":1,"status":"Expired"}`, "cl/ave", PreflightAuth, "caducada"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := xtreamPanel(t, tc.info)
			svc, _ := newSourceSvc(t, xtreamLib(srv.URL))
			lib := xtreamLib(srv.URL)
			lib.SourcePassword = tc.pass
			res := svc.PreflightSource(ctx, lib)
			if res.Status != tc.want || !strings.Contains(res.Message, tc.msg) {
				t.Errorf("res = %+v", res)
			}
		})
	}
}

func TestPreflightSource_NoEnsenaLaClave(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	svc, _ := newSourceSvc(t, xtreamLib(srv.URL))
	res := svc.PreflightSource(context.Background(), xtreamLib(srv.URL))
	srv.Close()
	caido := svc.PreflightSource(context.Background(), xtreamLib(srv.URL))
	for _, r := range []PreflightResult{res, caido} {
		if strings.Contains(r.Message, "ave") || strings.Contains(r.Message, "pepe") {
			t.Errorf("el mensaje lleva credenciales: %q", r.Message)
		}
	}
}

func tunerServer(t *testing.T, lineup string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/lineup.json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, lineup)
	}))
	t.Cleanup(srv.Close)
	return srv
}

const lineupJSON = `[
	{"GuideNumber":"1","GuideName":"La 1","URL":"http://127.0.0.1:5004/auto/v1"},
	{"GuideNumber":"5.1","GuideName":"Antena 3","URL":"http://127.0.0.1:5004/auto/v5.1"},
	{"GuideNumber":"9","GuideName":"De pago","DRM":1,"URL":"http://127.0.0.1:5004/auto/v9"}]`

type countingProber struct{ n int }

func (p *countingProber) ProbeNow(context.Context, string) (ProbeSummary, error) {
	p.n++
	return ProbeSummary{}, nil
}

func TestHDHomeRun_ImportaSinComprobarCanales(t *testing.T) {
	srv := tunerServer(t, lineupJSON)
	lib := &librarymodel.Library{ID: "h", SourceType: librarymodel.SourceHDHomeRun, SourceURL: srv.URL}
	svc, repos := newSourceSvc(t, lib)
	prober := &countingProber{}
	svc.SetProberWorker(prober)
	ctx := context.Background()

	n, err := svc.RefreshM3U(ctx, "h")
	if err != nil || n != 2 {
		t.Fatalf("n = %d, err = %v; want 2 (sin el protegido)", n, err)
	}
	svc.Shutdown()
	if prober.n != 0 {
		t.Error("comprobar los canales ocupa los receptores del sintonizador")
	}

	chs, _ := repos.Channels.ListByLibrary(ctx, "h", false)
	id := chs[0].ID
	if !svc.IsTunerURL(ctx, id, "http://127.0.0.1:5004/auto/v1") {
		t.Error("la URL del propio sintonizador debe pasar")
	}
	if svc.IsTunerURL(ctx, id, "http://192.168.1.1/admin") {
		t.Error("otra dirección de la LAN no debe pasar")
	}
}

func TestHDHomeRun_SinCanalesNoBorraLosQueHay(t *testing.T) {
	lineup := lineupJSON
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, lineup) }))
	defer srv.Close()
	svc, repos := newSourceSvc(t, &librarymodel.Library{ID: "h", SourceType: librarymodel.SourceHDHomeRun, SourceURL: srv.URL})
	ctx := context.Background()
	if _, err := svc.RefreshM3U(ctx, "h"); err != nil {
		t.Fatal(err)
	}
	lineup = `[]`
	if _, err := svc.RefreshM3U(ctx, "h"); err == nil {
		t.Error("una lista vacía debe dar error")
	}
	if chs, _ := repos.Channels.ListByLibrary(ctx, "h", false); len(chs) != 2 {
		t.Errorf("canales = %d, want 2", len(chs))
	}
}

func TestPreflightSource_HDHomeRun(t *testing.T) {
	ctx := context.Background()
	svc := newPreflightSvc(t)
	for lineup, want := range map[string]PreflightStatus{
		lineupJSON: PreflightOK, `[]`: PreflightEmpty, `<html>`: PreflightHTML,
	} {
		srv := tunerServer(t, lineup)
		res := svc.PreflightSource(ctx, &librarymodel.Library{SourceType: librarymodel.SourceHDHomeRun, SourceURL: srv.URL})
		if res.Status != want {
			t.Errorf("%.10q: %+v, want %s", lineup, res, want)
		}
	}
}

// Ni las cuentas Xtream, que suelen permitir una sola conexión: comprobar
// canales echaba a quien estaba viendo la tele.
func TestProberWorker_NoTocaLosSintonizadoresNiLasCuentas(t *testing.T) {
	chans := &fakeChanLister{byLib: map[string][]*iptvmodel.Channel{}}
	libs := &fakeLibLister{libs: []*librarymodel.Library{
		{ID: "h", ContentType: "livetv", SourceType: librarymodel.SourceHDHomeRun},
		{ID: "x", ContentType: "livetv", SourceType: librarymodel.SourceXtream},
		{ID: "g", ContentType: "livetv", SourceType: librarymodel.SourceM3U, M3UURL: "http://prov.example:8080/get.php?username=u&password=p"},
		{ID: "m", ContentType: "livetv", SourceType: librarymodel.SourceM3U},
	}}
	w, err := NewProberWorker(NewProber(nil, nil), libs, chans, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	w.runOnce(context.Background())
	for id, want := range map[string]int{"h": 0, "x": 0, "g": 0, "m": 1} {
		if got := chans.callCount(id); got != want {
			t.Errorf("%s = %d, want %d", id, got, want)
		}
	}
}

func TestXtream_SoloAdultosNoBorraLosQueHay(t *testing.T) {
	streams := `[{"num":1,"name":"La 1","stream_id":101,"category_id":"7"}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("action") {
		case "get_live_categories":
			fmt.Fprint(w, `[{"category_id":"7","category_name":"ES"},{"category_id":"9","category_name":"XXX"}]`)
		case "get_live_streams":
			fmt.Fprint(w, streams)
		default:
			fmt.Fprint(w, `{"user_info":{"auth":1,"status":"Active"}}`)
		}
	}))
	defer srv.Close()
	unblockLoopback(t)
	svc, repos := newSourceSvc(t, xtreamLib(srv.URL))
	ctx := context.Background()
	if n, err := svc.RefreshM3U(ctx, "x"); err != nil || n != 1 {
		t.Fatalf("n = %d, err = %v", n, err)
	}
	streams = `[{"num":3,"name":"Adultos","stream_id":103,"category_id":"9"}]`
	if _, err := svc.RefreshM3U(ctx, "x"); err == nil {
		t.Error("sin canales tras los filtros debe dar error")
	}
	if chs, _ := repos.Channels.ListByLibrary(ctx, "x", false); len(chs) != 1 {
		t.Errorf("canales = %d, want 1", len(chs))
	}
}
