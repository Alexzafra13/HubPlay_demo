package uploads_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hubplay/internal/api/handlers/uploads"
	"hubplay/internal/auth"
	"hubplay/internal/db"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/testutil"
)

type fakeAudit struct {
	rows    []db.UploadAuditRow
	removed string
	moved   [2]string
}

func (f *fakeAudit) ListByUser(context.Context, string, int) ([]db.UploadAuditRow, error) {
	return f.rows, nil
}

func (f *fakeAudit) FileRemoved(_ context.Context, _, path string) error {
	f.removed = path
	return nil
}

func (f *fakeAudit) FileMoved(_ context.Context, _, from, to string) error {
	f.moved = [2]string{from, to}
	return nil
}

func TestListMine_NoEnsenaLaRutaDelServidor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Ocean_s.mkv")
	h := uploads.NewUploadsHandler(&fakeAudit{rows: []db.UploadAuditRow{{OriginalName: "Ocean's.mkv", FinalPath: path}}})
	req := httptest.NewRequest(http.MethodGet, "/uploads/mine", nil)
	rr := httptest.NewRecorder()
	h.ListMine(rr, req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{UserID: "u"})))

	body := rr.Body.String()
	if !strings.Contains(body, `"saved_as":"Ocean_s.mkv"`) || strings.Contains(body, "final_path") {
		t.Errorf("respuesta: %s", body)
	}
}

func TestRenameYDelete_AvisanAlHistorial(t *testing.T) {
	lib, root := makeLib(t, "lib", "Pelis")
	if err := os.WriteFile(filepath.Join(root, "a.mkv"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	audit := &fakeAudit{}
	mux := mountBrowseFull(uploads.NewUploadBrowseHandler(&fakeListForUserSvc{libs: []*librarymodel.Library{lib}}, audit, testutil.NopLogger()))

	doBrowseRequest(mux, "POST", "/libraries/lib/files/rename", `{"from":"a.mkv","to":"b.mkv"}`, "u")
	if want := [2]string{filepath.Join(root, "a.mkv"), filepath.Join(root, "b.mkv")}; audit.moved != want {
		t.Errorf("movido = %v", audit.moved)
	}
	doBrowseRequest(mux, "DELETE", "/libraries/lib/files?path=b.mkv", "", "u")
	if audit.removed != filepath.Join(root, "b.mkv") {
		t.Errorf("borrado = %q", audit.removed)
	}
}
