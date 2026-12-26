package stream

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	librarymodel "hubplay/internal/library/model"
)

func TestSpeedResult_Best(t *testing.T) {
	weak := &speedResult{Speeds: map[string]float64{"1080p": 1.2, "720p": 2, "480p": 4.5}}
	strong := &speedResult{Speeds: map[string]float64{"1080p": 12}}
	for _, c := range []struct {
		name   string
		r      *speedResult
		height int
		hdr    bool
		others int
		want   string
	}{
		{"sin medir, como siempre", nil, 2160, true, 1, "1080p"},
		{"flojo, 1080p", weak, 1080, false, 0, "720p"},
		{"flojo, 1080p con otro", weak, 1080, false, 1, "480p"},
		{"flojo, 4K", weak, 2160, false, 0, "480p"},
		{"flojo, 4K HDR: no baja de 480p", weak, 1606, true, 0, "480p"},
		{"fuerte, 4K HDR", strong, 2160, true, 0, "1080p"},
		{"fuerte, 4K HDR con dos más: solo se midió 1080p", strong, 2160, true, 2, "480p"},
	} {
		if got := c.r.best(c.height, c.hdr, c.others); got != c.want {
			t.Errorf("%s: %s, quería %s", c.name, got, c.want)
		}
	}
	if !weak.limits() || strong.limits() {
		t.Error("limits: solo el flojo se queda corto")
	}
}

// Un equipo flojo no anuncia en automático lo que no aguanta, pero lo
// elegido a mano se respeta.
func TestVariants_EquipoFlojo(t *testing.T) {
	f := newStartFixture(t)
	f.add(t, "peli", "avi", "mpeg4")
	ctx := context.Background()
	item, _ := f.m.items.GetByID(ctx, "peli")
	streams := []*librarymodel.MediaStream{{StreamType: "video", Codec: "mpeg4", Width: 1920, Height: 1080}}
	req := startReq("peli", nil)
	req.ProfileName = ""

	if got := f.m.Variants(ctx, item, streams, req); got[0] != "1080p" {
		t.Errorf("sin medir = %v, quiero todas", got)
	}
	f.m.speed.Store(&speedResult{Speeds: map[string]float64{"1080p": 1.2, "720p": 2, "480p": 4.5}})
	if got := f.m.Variants(ctx, item, streams, req); !slices.Equal(got, []string{"720p", "480p", "360p"}) {
		t.Errorf("flojo = %v, quiero de 720p para abajo", got)
	}
	// Con otra conversión en marcha baja más; la propia no cuenta.
	f.m.sessions[SessionKey("otro", "peli2", "1080p", -1, -1, "")] = &ManagedSession{}
	f.m.sessions[SessionKey(req.UserID, "peli", "1080p", -1, -1, "")] = &ManagedSession{}
	if got := f.m.Variants(ctx, item, streams, req); !slices.Equal(got, []string{"480p", "360p"}) {
		t.Errorf("flojo con otro = %v, quiero de 480p para abajo", got)
	}
	clear(f.m.sessions)
	// Una fuente pequeña nunca se queda sin variantes.
	small := []*librarymodel.MediaStream{{StreamType: "video", Codec: "mpeg4", Width: 320, Height: 240}}
	if got := f.m.Variants(ctx, item, small, req); !slices.Equal(got, []string{"360p"}) {
		t.Errorf("pequeña = %v", got)
	}
	req.ProfileName = "1080p"
	if got := f.m.Variants(ctx, item, streams, req); !slices.Equal(got, []string{"1080p-convert"}) {
		t.Errorf("a mano = %v, quiero 1080p", got)
	}
}

func TestSpeed_MideGuardaYRecupera(t *testing.T) {
	requireFFmpeg(t)
	f := newStartFixture(t)
	f.m.cfg.CacheDir = t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	speeds, err := f.m.measureSpeed(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if speeds["1080p"] <= 0 {
		t.Fatalf("medida: %v", speeds)
	}
	f.m.saveSpeed(map[string]float64{"1080p": 3, "720p": 2})
	f.m.saveSpeed(map[string]float64{"1080p": 1, "720p": 4}) // se queda lo mejor
	f.m.speed.Store(nil)
	f.m.loadSpeed()
	if r := f.m.speed.Load(); r == nil || r.Speeds["1080p"] != 3 || r.Speeds["720p"] != 4 {
		t.Fatalf("recuperado: %+v", r)
	}

	// Con otra configuración, lo guardado no vale.
	f.m.speed.Store(nil)
	f.m.cfg.TranscodePreset = "slow"
	f.m.loadSpeed()
	if r := f.m.speed.Load(); r != nil {
		t.Errorf("de otra configuración: %+v", r)
	}
	if _, err := os.Stat(f.m.speedFile()); err != nil {
		t.Error(err)
	}
}
