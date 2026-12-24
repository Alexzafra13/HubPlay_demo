package library_test

import (
	"context"
	"errors"
	"testing"

	"hubplay/internal/domain"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
)

func TestService_FuentesIPTV(t *testing.T) {
	svc := newTestLibraryService(t)
	ctx := context.Background()
	xtream := library.SourceFields{SourceType: "xtream", BaseURL: "http://tv.example:8080", Username: "u", Password: "p"}

	for name, f := range map[string]library.SourceFields{
		"tipo desconocido":     {SourceType: "plex"},
		"xtream sin servidor":  {SourceType: "xtream", Username: "u", Password: "p"},
		"xtream sin clave":     {SourceType: "xtream", BaseURL: xtream.BaseURL, Username: "u"},
		"xtream formato raro":  {SourceType: "xtream", BaseURL: xtream.BaseURL, Username: "u", Password: "p", XtreamFormat: "x"},
		"hdhomerun sin URL":    {SourceType: "hdhomerun"},
		"hdhomerun sin http":   {SourceType: "hdhomerun", TunerURL: "192.168.1.50"},
		"sin tipo ni m3u":      {},
		"user-agent 2 líneas":  {SourceType: "m3u_file", UserAgent: "a\nX: 1"},
		"m3u con otros campos": {SourceType: "m3u", BaseURL: xtream.BaseURL},
	} {
		_, err := svc.Create(ctx, library.CreateRequest{Name: "TV", ContentType: "livetv", SourceFields: f})
		if !errors.Is(err, domain.ErrValidation) {
			t.Errorf("%s: err = %v, want ErrValidation", name, err)
		}
	}

	// Pegar la dirección entera deja solo el servidor.
	pasted := xtream
	pasted.BaseURL = " http://tv.example:8080/get.php?username=u&password=p&type=m3u_plus "
	lib, err := svc.Create(ctx, library.CreateRequest{Name: "TV", ContentType: "livetv", SourceFields: pasted})
	if err != nil {
		t.Fatal(err)
	}
	if lib.SourceURL != xtream.BaseURL || lib.XtreamFormat != librarymodel.XtreamAPI || !lib.XtreamVOD {
		t.Errorf("lib = %+v", lib)
	}

	// Editar sin contraseña conserva la guardada.
	user, empty := "nuevo", ""
	if _, err := svc.Update(ctx, lib.ID, library.UpdateRequest{
		SourceUpdate: library.SourceUpdate{Username: &user, Password: &empty},
	}); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.GetByID(ctx, lib.ID)
	if got.SourceUsername != "nuevo" || got.SourcePassword != "p" || got.SourceURL != xtream.BaseURL {
		t.Errorf("tras editar = %+v", got)
	}

	// Las películas y series se quitan, y editar otra cosa no las devuelve.
	off, other := false, "otro"
	for _, u := range []library.SourceUpdate{{XtreamVOD: &off}, {Username: &other}} {
		if _, err := svc.Update(ctx, lib.ID, library.UpdateRequest{SourceUpdate: u}); err != nil {
			t.Fatal(err)
		}
		if got, _ = svc.GetByID(ctx, lib.ID); got.XtreamVOD {
			t.Errorf("películas y series tras %+v: siguen puestas", u)
		}
	}

	// Cambiar de tipo borra las credenciales del anterior.
	kind, tuner := "hdhomerun", "http://192.168.1.50:9995/lineup.json"
	if _, err := svc.Update(ctx, lib.ID, library.UpdateRequest{
		SourceUpdate: library.SourceUpdate{SourceType: &kind, TunerURL: &tuner},
	}); err != nil {
		t.Fatal(err)
	}
	got, _ = svc.GetByID(ctx, lib.ID)
	if got.SourceURL != "http://192.168.1.50:9995" || got.SourceUsername != "" || got.SourcePassword != "" || got.XtreamFormat != "" {
		t.Errorf("tras cambiar de tipo = %+v", got)
	}
}
