package admin

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/shirou/gopsutil/v4/disk"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

type storageFakes struct{ path string }

func (f storageFakes) List(context.Context) ([]*librarymodel.Library, error) {
	return []*librarymodel.Library{
		{ID: "pelis", Name: "Pelis", ContentType: "movies", Paths: []string{f.path}},
		{ID: "tele", Name: "Tele", ContentType: "livetv"},
	}, nil
}

func (f storageFakes) SumItemSizesByLibrary(context.Context) (map[string]librarymodel.LibrarySizeRow, error) {
	return map[string]librarymodel.LibrarySizeRow{"pelis": {TotalBytes: 700, FileCount: 2}}, nil
}

// En Windows no salía ningún disco: se comparaba con "/".
func TestAdminStorage_Disks_EncuentraElDiscoDeLaBiblioteca(t *testing.T) {
	fakes := storageFakes{path: t.TempDir()}
	rr := httptest.NewRecorder()
	NewAdminStorageHandler(fakes, fakes, testutil.NopLogger()).Disks(rr, httptest.NewRequest("GET", "/", nil))

	var out struct {
		Data struct {
			Disks []diskWire `json:"disks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data.Disks) != 1 || out.Data.Disks[0].TotalBytes == 0 {
		t.Fatalf("discos = %+v", out.Data.Disks)
	}
	if libs := out.Data.Disks[0].Libraries; len(libs) != 1 || libs[0].SizeBytes != 700 {
		t.Errorf("bibliotecas = %+v", libs)
	}
}

func TestMountFor(t *testing.T) {
	if runtime.GOOS == "windows" {
		for path, want := range map[string]string{`D:\Pelis`: `D:\`, `d:\Series\x`: `D:\`, `\\nas\cine\pelis`: `\\NAS\CINE\`} {
			if got, _ := mountFor(path, nil); got != want {
				t.Errorf("%s = %q, quería %q", path, got, want)
			}
		}
		return
	}
	mounts := []disk.PartitionStat{
		{Mountpoint: "/", Fstype: "overlay"},
		{Mountpoint: "/mnt/nas", Fstype: "nfs4"},
		{Mountpoint: "/mnt", Fstype: "ext4"},
	}
	for path, want := range map[string]string{"/mnt/nas/pelis": "nfs4", "/mnt/nas": "nfs4", "/mnt/nasa": "ext4", "/pelis": "overlay"} {
		if _, got := mountFor(filepath.FromSlash(path), mounts); got != want {
			t.Errorf("%s = %q, quería %q", path, got, want)
		}
	}
}
