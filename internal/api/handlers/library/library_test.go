package libhandler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	"hubplay/internal/domain"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/scanner"
	"hubplay/internal/testutil"
)

// ─── Fake LibraryService ────────────────────────────────────────────────────
//
// The interface has ~16 methods; the handler only exercises a subset. The fake
// fields below are set only for methods a given test actually uses — the rest
// return zero values.

type libFakeService struct {
	createFn        func(ctx context.Context, req library.CreateRequest) (*librarymodel.Library, error)
	getByIDFn       func(ctx context.Context, id string) (*librarymodel.Library, error)
	listFn          func(ctx context.Context) ([]*librarymodel.Library, error)
	listForUserFn   func(ctx context.Context, userID string) ([]*librarymodel.Library, error)
	updateFn        func(ctx context.Context, id string, req library.UpdateRequest) (*librarymodel.Library, error)
	deleteFn        func(ctx context.Context, id string) error
	scanFn          func(ctx context.Context, id string, refresh ...bool) error
	listItemsFn     func(ctx context.Context, f librarymodel.ItemFilter) ([]*librarymodel.Item, int, error)
	latestFn        func(ctx context.Context, libraryID, itemType string, limit int) ([]*librarymodel.Item, error)
	latestTitlesFn  func(libraryIDs []string, movies bool, capRating string) ([]*librarymodel.LatestTitle, error)
	itemCountFn     func(ctx context.Context, libraryID string) (int, error)
	getItemFn       func(ctx context.Context, id string) (*librarymodel.Item, error)
	getChildrenFn   func(ctx context.Context, id string) ([]*librarymodel.Item, error)
	getStreamsFn    func(ctx context.Context, id string) ([]*librarymodel.MediaStream, error)
	getItemImagesFn func(ctx context.Context, id string) ([]*librarymodel.Image, error)
	genres          []librarymodel.GenreCount
	// Access surface — used by the admin user-libraries matrix tests.
	userHasAccessFn    func(ctx context.Context, userID, libraryID string) (bool, error)
	grantAccessFn      func(ctx context.Context, userID, libraryID string) error
	revokeAccessFn     func(ctx context.Context, userID, libraryID string) error
	listAccessFn       func(ctx context.Context, userID string) ([]string, error)
	replaceAccessFn    func(ctx context.Context, userID string, libraryIDs []string) error
	replaceAccessCalls []replaceAccessCall
	// Personal IPTV shortcut — set by the matching handler test.
	createPersonalIPTVFn    func(ctx context.Context, ownerUserID string, req library.CreateRequest) (*librarymodel.Library, error)
	createPersonalIPTVCalls []createPersonalIPTVCall
}

type createPersonalIPTVCall struct {
	OwnerUserID string
	Req         library.CreateRequest
}

type replaceAccessCall struct {
	UserID     string
	LibraryIDs []string
}

func (s *libFakeService) Create(ctx context.Context, req library.CreateRequest) (*librarymodel.Library, error) {
	if s.createFn != nil {
		return s.createFn(ctx, req)
	}
	return nil, errors.New("create: not configured")
}

func (s *libFakeService) GetByID(ctx context.Context, id string) (*librarymodel.Library, error) {
	if s.getByIDFn != nil {
		return s.getByIDFn(ctx, id)
	}
	return nil, domain.NewNotFound("library")
}

func (s *libFakeService) List(ctx context.Context) ([]*librarymodel.Library, error) {
	if s.listFn != nil {
		return s.listFn(ctx)
	}
	return nil, nil
}

func (s *libFakeService) ListForUser(ctx context.Context, userID string) ([]*librarymodel.Library, error) {
	if s.listForUserFn != nil {
		return s.listForUserFn(ctx, userID)
	}
	return nil, nil
}

func (s *libFakeService) Update(ctx context.Context, id string, req library.UpdateRequest) (*librarymodel.Library, error) {
	if s.updateFn != nil {
		return s.updateFn(ctx, id, req)
	}
	return nil, errors.New("update: not configured")
}

func (s *libFakeService) Delete(ctx context.Context, id string) error {
	if s.deleteFn != nil {
		return s.deleteFn(ctx, id)
	}
	return nil
}

func (s *libFakeService) Scan(ctx context.Context, id string, refresh ...bool) error {
	if s.scanFn != nil {
		return s.scanFn(ctx, id, refresh...)
	}
	return nil
}

func (s *libFakeService) ScanSync(_ context.Context, _ string) (*scanner.ScanResult, error) {
	return nil, nil
}

func (s *libFakeService) IsScanning(_ string) bool { return false }

func (s *libFakeService) ListItems(ctx context.Context, f librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
	if s.listItemsFn != nil {
		return s.listItemsFn(ctx, f)
	}
	return nil, 0, nil
}

func (s *libFakeService) GetItem(ctx context.Context, id string) (*librarymodel.Item, error) {
	if s.getItemFn != nil {
		return s.getItemFn(ctx, id)
	}
	return nil, domain.NewNotFound("item")
}
func (s *libFakeService) GetItemChildren(ctx context.Context, id string) ([]*librarymodel.Item, error) {
	if s.getChildrenFn != nil {
		return s.getChildrenFn(ctx, id)
	}
	return nil, nil
}
func (s *libFakeService) GetItemChildCounts(_ context.Context, _ []string) (map[string]int, error) {
	return map[string]int{}, nil
}
func (s *libFakeService) GetItemStreams(ctx context.Context, id string) ([]*librarymodel.MediaStream, error) {
	if s.getStreamsFn != nil {
		return s.getStreamsFn(ctx, id)
	}
	return nil, nil
}
func (s *libFakeService) GetItemImages(ctx context.Context, id string) ([]*librarymodel.Image, error) {
	if s.getItemImagesFn != nil {
		return s.getItemImagesFn(ctx, id)
	}
	return nil, nil
}

func (s *libFakeService) LatestItems(ctx context.Context, libraryID, itemType string, limit int, _ string) ([]*librarymodel.Item, error) {
	if s.latestFn != nil {
		return s.latestFn(ctx, libraryID, itemType, limit)
	}
	return nil, nil
}

func (s *libFakeService) LatestTitles(_ context.Context, libraryIDs []string, movies bool, _ int, capRating string) ([]*librarymodel.LatestTitle, error) {
	if s.latestTitlesFn != nil {
		return s.latestTitlesFn(libraryIDs, movies, capRating)
	}
	return nil, nil
}

func (s *libFakeService) ItemCount(ctx context.Context, libraryID string) (int, error) {
	if s.itemCountFn != nil {
		return s.itemCountFn(ctx, libraryID)
	}
	return 0, nil
}

func (s *libFakeService) UserHasAccess(ctx context.Context, userID, libraryID string) (bool, error) {
	if s.userHasAccessFn != nil {
		return s.userHasAccessFn(ctx, userID, libraryID)
	}
	return true, nil
}

func (s *libFakeService) GrantAccess(ctx context.Context, userID, libraryID string) error {
	if s.grantAccessFn != nil {
		return s.grantAccessFn(ctx, userID, libraryID)
	}
	return nil
}
func (s *libFakeService) RevokeAccess(ctx context.Context, userID, libraryID string) error {
	if s.revokeAccessFn != nil {
		return s.revokeAccessFn(ctx, userID, libraryID)
	}
	return nil
}
func (s *libFakeService) ListAccessByUser(ctx context.Context, userID string) ([]string, error) {
	if s.listAccessFn != nil {
		return s.listAccessFn(ctx, userID)
	}
	return nil, nil
}
func (s *libFakeService) ReplaceAccess(ctx context.Context, userID string, libraryIDs []string) error {
	s.replaceAccessCalls = append(s.replaceAccessCalls, replaceAccessCall{UserID: userID, LibraryIDs: append([]string(nil), libraryIDs...)})
	if s.replaceAccessFn != nil {
		return s.replaceAccessFn(ctx, userID, libraryIDs)
	}
	return nil
}

func (s *libFakeService) CreatePersonalIPTV(ctx context.Context, ownerUserID string, req library.CreateRequest) (*librarymodel.Library, error) {
	s.createPersonalIPTVCalls = append(s.createPersonalIPTVCalls, createPersonalIPTVCall{OwnerUserID: ownerUserID, Req: req})
	if s.createPersonalIPTVFn != nil {
		return s.createPersonalIPTVFn(ctx, ownerUserID, req)
	}
	return nil, errors.New("createPersonalIPTV: not configured")
}

func (s *libFakeService) ListGenres(_ context.Context, _ string) ([]librarymodel.GenreCount, error) {
	if s.genres == nil {
		return nil, nil
	}
	return s.genres, nil
}

// ─── Fake handlers.MetadataRepository ────────────────────────────────────────────────

type libFakeMetadataRepo struct {
	byID map[string]*librarymodel.Metadata
}

func (r *libFakeMetadataRepo) GetByItemID(_ context.Context, itemID string) (*librarymodel.Metadata, error) {
	if m, ok := r.byID[itemID]; ok {
		return m, nil
	}
	return nil, domain.NewNotFound("metadata")
}

func (r *libFakeMetadataRepo) GetMetadataBatch(_ context.Context, ids []string) (map[string]*librarymodel.Metadata, error) {
	out := map[string]*librarymodel.Metadata{}
	for _, id := range ids {
		if m, ok := r.byID[id]; ok {
			out[id] = m
		}
	}
	return out, nil
}

// Compile-time checks.
var (
	_ libraryOps                  = (*libFakeService)(nil)
	_ handlers.MetadataRepository = (*libFakeMetadataRepo)(nil)
)

// ─── Env ────────────────────────────────────────────────────────────────────

type libTestEnv struct {
	t        *testing.T
	svc      *libFakeService
	images   *fakeImageRepo // reused from image_test.go
	meta     *libFakeMetadataRepo
	userData *progressFakeUserData
	handler  *LibraryHandler
	router   chi.Router
}

func newLibTestEnv(t *testing.T) *libTestEnv {
	t.Helper()
	env := &libTestEnv{
		t:        t,
		svc:      &libFakeService{},
		images:   newFakeImageRepo(),
		meta:     &libFakeMetadataRepo{byID: map[string]*librarymodel.Metadata{}},
		userData: newProgressFakeUserData(),
	}
	env.handler = NewLibraryHandler(env.svc, env.images, env.meta, env.userData, nil, nil, testutil.NopLogger())

	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/libraries", env.handler.Create)
		r.Get("/libraries", env.handler.List)
		r.Get("/libraries/latest-items", env.handler.LatestItems)
		r.Get("/libraries/{id}", env.handler.Get)
		r.Put("/libraries/{id}", env.handler.Update)
		r.Delete("/libraries/{id}", env.handler.Delete)
		r.Post("/libraries/{id}/scan", env.handler.Scan)
		r.Get("/libraries/browse", env.handler.Browse)
		r.Get("/libraries/{id}/items", env.handler.Items)
		// Cross-library catalogue (mounted at /items in production).
		r.Get("/items", env.handler.AllItems)
	})
	env.router = r
	return env
}

func (e *libTestEnv) do(method, path, body string, claims *auth.Claims) *httptest.ResponseRecorder {
	e.t.Helper()
	var req *http.Request
	if body != "" {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	if claims != nil {
		req = req.WithContext(auth.WithClaims(req.Context(), claims))
	}
	rr := httptest.NewRecorder()
	e.router.ServeHTTP(rr, req)
	return rr
}

func libDecodeData(t *testing.T, rr *httptest.ResponseRecorder) any {
	t.Helper()
	var out map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out["data"]
}

func adminClaims() *auth.Claims { return &auth.Claims{UserID: "u-1", Role: "admin"} }
func userClaims() *auth.Claims  { return &auth.Claims{UserID: "u-2", Role: "user"} }

// ─── Create ─────────────────────────────────────────────────────────────────

func TestLibraryHandler_Create_HappyPath(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.createFn = func(_ context.Context, req library.CreateRequest) (*librarymodel.Library, error) {
		return &librarymodel.Library{
			ID: "lib-new", Name: req.Name, ContentType: req.ContentType,
			ScanMode: req.ScanMode, Paths: req.Paths,
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}, nil
	}
	body := `{"name":"Movies","content_type":"movies","paths":["/m"],"scan_mode":"auto"}`
	rr := env.do(http.MethodPost, "/api/v1/libraries", body, nil)
	if rr.Code != http.StatusCreated {
		t.Fatalf("status: got %d want 201, body: %s", rr.Code, rr.Body.String())
	}
	data, _ := libDecodeData(t, rr).(map[string]any)
	if data["id"] != "lib-new" || data["name"] != "Movies" {
		t.Errorf("shape: %v", data)
	}
}

func TestLibraryHandler_Create_InvalidJSON_400(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	rr := env.do(http.MethodPost, "/api/v1/libraries", `{not json`, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status: %d", rr.Code)
	}
}

func TestLibraryHandler_Create_ServiceError_Mapped(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.createFn = func(_ context.Context, _ library.CreateRequest) (*librarymodel.Library, error) {
		return nil, domain.NewAlreadyExists("library")
	}
	rr := env.do(http.MethodPost, "/api/v1/libraries", `{"name":"X"}`, nil)
	if rr.Code != http.StatusConflict {
		t.Fatalf("status: got %d want 409", rr.Code)
	}
}

// ─── List ───────────────────────────────────────────────────────────────────

func TestLibraryHandler_List_Unauthenticated_401(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	rr := env.do(http.MethodGet, "/api/v1/libraries", "", nil)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status: %d", rr.Code)
	}
}

func TestLibraryHandler_List_Admin_UsesListAll(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	adminHit, userHit := false, false
	env.svc.listFn = func(_ context.Context) ([]*librarymodel.Library, error) {
		adminHit = true
		return []*librarymodel.Library{{ID: "lib-1", Name: "L1"}}, nil
	}
	env.svc.listForUserFn = func(_ context.Context, _ string) ([]*librarymodel.Library, error) {
		userHit = true
		return nil, nil
	}
	rr := env.do(http.MethodGet, "/api/v1/libraries", "", adminClaims())
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d", rr.Code)
	}
	if !adminHit || userHit {
		t.Errorf("admin should use List, not ListForUser")
	}
}

func TestLibraryHandler_List_User_UsesListForUser(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.listForUserFn = func(_ context.Context, userID string) ([]*librarymodel.Library, error) {
		if userID != "u-2" {
			t.Errorf("userID: %q", userID)
		}
		return []*librarymodel.Library{{ID: "lib-1"}}, nil
	}
	env.svc.itemCountFn = func(_ context.Context, _ string) (int, error) { return 42, nil }

	rr := env.do(http.MethodGet, "/api/v1/libraries", "", userClaims())
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d", rr.Code)
	}
	data, _ := libDecodeData(t, rr).([]any)
	if len(data) != 1 {
		t.Fatalf("want 1 entry, got %d", len(data))
	}
	entry, _ := data[0].(map[string]any)
	if entry["item_count"] != float64(42) {
		t.Errorf("item_count not attached: %v", entry["item_count"])
	}
}

// Las URLs de las listas llevan el usuario y la clave: solo para admin. La
// contraseña de Xtream, para nadie.
func TestLibraryHandler_FuenteIPTV_SoloAdmin(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	lib := &librarymodel.Library{
		ID: "lib-1", ContentType: "livetv", SourceType: librarymodel.SourceXtream,
		SourceURL: "http://tv.example", SourceUsername: "pepe", SourcePassword: "s3creta",
		EPGURL: "http://guia.example/epg.xml",
	}
	env.svc.listFn = func(context.Context) ([]*librarymodel.Library, error) { return []*librarymodel.Library{lib}, nil }
	env.svc.listForUserFn = func(context.Context, string) ([]*librarymodel.Library, error) {
		return []*librarymodel.Library{lib}, nil
	}

	admin := env.do(http.MethodGet, "/api/v1/libraries", "", adminClaims()).Body.String()
	user := env.do(http.MethodGet, "/api/v1/libraries", "", userClaims()).Body.String()
	if !strings.Contains(admin, `"username":"pepe"`) || !strings.Contains(admin, `"base_url":"http://tv.example"`) {
		t.Errorf("admin sin los datos de la fuente: %s", admin)
	}
	if strings.Contains(admin, "s3creta") {
		t.Error("la contraseña no debe salir en la API")
	}
	for _, secret := range []string{"pepe", "tv.example", "guia.example", "s3creta"} {
		if strings.Contains(user, secret) {
			t.Errorf("un usuario normal ve %q: %s", secret, user)
		}
	}
}

// ─── Get ────────────────────────────────────────────────────────────────────

func TestLibraryHandler_Get_HappyPath(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.getByIDFn = func(_ context.Context, id string) (*librarymodel.Library, error) {
		return &librarymodel.Library{ID: id, Name: "Movies"}, nil
	}
	env.svc.itemCountFn = func(_ context.Context, _ string) (int, error) { return 7, nil }
	rr := env.do(http.MethodGet, "/api/v1/libraries/lib-1", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d", rr.Code)
	}
	data, _ := libDecodeData(t, rr).(map[string]any)
	if data["id"] != "lib-1" || data["item_count"] != float64(7) {
		t.Errorf("shape: %v", data)
	}
}

func TestLibraryHandler_Get_NotFound_404(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	// Default getByIDFn nil → returns NewNotFound("library") via the fake's fallback.
	rr := env.do(http.MethodGet, "/api/v1/libraries/missing", "", nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status: got %d want 404", rr.Code)
	}
}

// El handler mapea errores genéricos del service (no AppError) a 500 vía
// handleServiceError default case. Pin: si en algún momento se filtran
// errores opacos del repo (driver SQL caído, contexto cancelado),
// el cliente recibe 500 (no 404, que ocultaría el problema).
func TestLibraryHandler_Get_ServiceError_500(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.getByIDFn = func(_ context.Context, _ string) (*librarymodel.Library, error) {
		return nil, errors.New("db: connection refused")
	}
	rr := env.do(http.MethodGet, "/api/v1/libraries/lib-1", "", nil)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d want 500", rr.Code)
	}
}

// ─── Update ─────────────────────────────────────────────────────────────────

func TestLibraryHandler_Update_HappyPath(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.updateFn = func(_ context.Context, id string, req library.UpdateRequest) (*librarymodel.Library, error) {
		return &librarymodel.Library{ID: id, Name: req.Name, ContentType: req.ContentType}, nil
	}
	body := `{"name":"Renamed","content_type":"movies","paths":["/x"],"scan_mode":"manual"}`
	rr := env.do(http.MethodPut, "/api/v1/libraries/lib-1", body, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d", rr.Code)
	}
	data, _ := libDecodeData(t, rr).(map[string]any)
	if data["name"] != "Renamed" {
		t.Errorf("name: %v", data["name"])
	}
}

func TestLibraryHandler_Update_InvalidJSON_400(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	rr := env.do(http.MethodPut, "/api/v1/libraries/lib-1", `{not}`, nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status: %d", rr.Code)
	}
}

func TestLibraryHandler_Update_NotFound_404(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.updateFn = func(_ context.Context, _ string, _ library.UpdateRequest) (*librarymodel.Library, error) {
		return nil, domain.NewNotFound("library")
	}
	body := `{"name":"X","content_type":"movies","paths":["/m"],"scan_mode":"manual"}`
	rr := env.do(http.MethodPut, "/api/v1/libraries/missing", body, nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status: got %d want 404", rr.Code)
	}
}

func TestLibraryHandler_Update_ServiceError_500(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.updateFn = func(_ context.Context, _ string, _ library.UpdateRequest) (*librarymodel.Library, error) {
		return nil, errors.New("db: write timeout")
	}
	body := `{"name":"X","content_type":"movies","paths":["/m"],"scan_mode":"manual"}`
	rr := env.do(http.MethodPut, "/api/v1/libraries/lib-1", body, nil)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d want 500", rr.Code)
	}
}

// ─── Delete ─────────────────────────────────────────────────────────────────

func TestLibraryHandler_Delete_HappyPath(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	var got string
	env.svc.deleteFn = func(_ context.Context, id string) error { got = id; return nil }
	rr := env.do(http.MethodDelete, "/api/v1/libraries/lib-1", "", nil)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("status: %d", rr.Code)
	}
	if got != "lib-1" {
		t.Errorf("Delete called with: %q", got)
	}
}

func TestLibraryHandler_Delete_NotFound_404(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.deleteFn = func(_ context.Context, _ string) error { return domain.NewNotFound("library") }
	rr := env.do(http.MethodDelete, "/api/v1/libraries/missing", "", nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status: %d", rr.Code)
	}
}

func TestLibraryHandler_Delete_ServiceError_500(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.deleteFn = func(_ context.Context, _ string) error {
		return errors.New("db: foreign key violation")
	}
	rr := env.do(http.MethodDelete, "/api/v1/libraries/lib-1", "", nil)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d want 500", rr.Code)
	}
}

// ─── Scan ───────────────────────────────────────────────────────────────────

func TestLibraryHandler_Scan_Accepted(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	var gotRefresh bool
	env.svc.scanFn = func(_ context.Context, _ string, refresh ...bool) error {
		if len(refresh) > 0 {
			gotRefresh = refresh[0]
		}
		return nil
	}
	rr := env.do(http.MethodPost, "/api/v1/libraries/lib-1/scan?refresh_metadata=true", "", nil)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status: got %d want 202", rr.Code)
	}
	if !gotRefresh {
		t.Errorf("refresh_metadata=true should propagate to service")
	}
}

func TestLibraryHandler_Scan_ServiceError_Mapped(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.scanFn = func(_ context.Context, _ string, _ ...bool) error {
		return domain.NewNotFound("library")
	}
	rr := env.do(http.MethodPost, "/api/v1/libraries/missing/scan", "", nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status: %d", rr.Code)
	}
}

// ─── Browse ─────────────────────────────────────────────────────────────────

func TestLibraryHandler_Browse_SensitivePath_403(t *testing.T) {
	t.Parallel()
	// The sensitive-path allowlist (internal/api/handlers/library.go)
	// is Unix-only — `/etc`, `/proc`, `/sys`, `/root` etc. all resolve
	// to `C:\etc` on Windows, which then trips the dir-not-found path
	// instead of the deny path. Skip on non-Unix; the deny logic is
	// covered by the path-prefix check itself, which is host-agnostic.
	if runtime.GOOS == "windows" {
		t.Skip("sensitive-path list is Unix-only; not meaningful on Windows")
	}
	env := newLibTestEnv(t)
	rr := env.do(http.MethodGet, "/api/v1/libraries/browse?path=/etc", "", nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("status: got %d want 403", rr.Code)
	}
}

func TestLibraryHandler_Browse_NonexistentPath_400(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	rr := env.do(http.MethodGet,
		"/api/v1/libraries/browse?path=/definitely/does/not/exist/zzz", "", nil)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status: got %d want 400", rr.Code)
	}
}

func TestLibraryHandler_Browse_ListsSubdirectories(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	root := t.TempDir()
	// Create two subdirs + one hidden dir (should be skipped) + one file.
	for _, name := range []string{"dir1", "dir2", ".hidden"} {
		if err := createDir(root, name); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	if err := createFile(root, "readme.txt"); err != nil {
		t.Fatalf("touch: %v", err)
	}
	rr := env.do(http.MethodGet,
		"/api/v1/libraries/browse?path="+url.QueryEscape(root), "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: got %d want 200, body: %s", rr.Code, rr.Body.String())
	}
	data, _ := libDecodeData(t, rr).(map[string]any)
	dirs, _ := data["directories"].([]any)
	if len(dirs) != 2 {
		t.Fatalf("dirs: got %d want 2 (hidden + file excluded)", len(dirs))
	}
	if got := rr.Header().Get("Cache-Control"); got != "private, max-age=30" {
		t.Errorf("Cache-Control = %q", got)
	}
}

// ─── Items ──────────────────────────────────────────────────────────────────

func TestLibraryHandler_Items_RespectsFilter(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	var gotFilter librarymodel.ItemFilter
	env.svc.listItemsFn = func(_ context.Context, f librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
		gotFilter = f
		return []*librarymodel.Item{{ID: "it-1", LibraryID: f.LibraryID, Title: "Movie A"}}, 100, nil
	}
	url := "/api/v1/libraries/lib-1/items?limit=25&offset=50&sort_by=title&sort_order=asc&type=movie&parent_id=p-1"
	rr := env.do(http.MethodGet, url, "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d", rr.Code)
	}
	if gotFilter.LibraryID != "lib-1" || gotFilter.Limit != 25 || gotFilter.Offset != 50 ||
		gotFilter.SortBy != "title" || gotFilter.SortOrder != "asc" ||
		gotFilter.Type != "movie" || gotFilter.ParentID != "p-1" {
		t.Errorf("filter passed: %+v", gotFilter)
	}
	data, _ := libDecodeData(t, rr).(map[string]any)
	if data["total"] != float64(100) || data["offset"] != float64(50) || data["limit"] != float64(25) {
		t.Errorf("pagination fields: %v", data)
	}
}

func TestLibraryHandler_Items_NextCursorOnFullPage(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.listItemsFn = func(_ context.Context, _ librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
		return []*librarymodel.Item{
			{ID: "a"}, {ID: "b"}, {ID: "c"},
		}, 300, nil
	}
	rr := env.do(http.MethodGet, "/api/v1/libraries/lib-1/items?limit=3", "", nil)
	data, _ := libDecodeData(t, rr).(map[string]any)
	if data["next_cursor"] != "c" {
		t.Errorf("next_cursor: %v want 'c'", data["next_cursor"])
	}
}

func TestLibraryHandler_Items_NoCursorWhenPartialPage(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.listItemsFn = func(_ context.Context, _ librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
		return []*librarymodel.Item{{ID: "a"}}, 1, nil
	}
	rr := env.do(http.MethodGet, "/api/v1/libraries/lib-1/items?limit=25", "", nil)
	data, _ := libDecodeData(t, rr).(map[string]any)
	if _, has := data["next_cursor"]; has {
		t.Errorf("next_cursor should be absent on partial page")
	}
}

func TestLibraryHandler_Items_EnrichesWithMetadata(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.listItemsFn = func(_ context.Context, _ librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
		return []*librarymodel.Item{{ID: "it-1", Title: "Movie"}}, 1, nil
	}
	env.meta.byID["it-1"] = &librarymodel.Metadata{
		ItemID: "it-1", Overview: "A movie", Tagline: "Big", GenresJSON: `["action","drama"]`,
	}
	rr := env.do(http.MethodGet, "/api/v1/libraries/lib-1/items?limit=10", "", nil)
	data, _ := libDecodeData(t, rr).(map[string]any)
	items, _ := data["items"].([]any)
	entry, _ := items[0].(map[string]any)
	if entry["overview"] != "A movie" || entry["tagline"] != "Big" {
		t.Errorf("metadata not attached: %v", entry)
	}
	genres, _ := entry["genres"].([]any)
	if len(genres) != 2 {
		t.Errorf("genres: %v", entry["genres"])
	}
}

func TestLibraryHandler_Items_IncludesUserDataWhenAuthenticated(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.listItemsFn = func(_ context.Context, _ librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
		return []*librarymodel.Item{
			{ID: "it-1", Title: "Watched", DurationTicks: 1_000},
			{ID: "it-2", Title: "InProgress", DurationTicks: 1_000},
			{ID: "it-3", Title: "Untouched", DurationTicks: 1_000},
		}, 3, nil
	}
	// Seed per-user state for u-2 (the userClaims fixture).
	env.userData.data["u-2:it-1"] = &librarymodel.UserData{
		UserID: "u-2", ItemID: "it-1", Completed: true, PlayCount: 1, PositionTicks: 1_000,
	}
	env.userData.data["u-2:it-2"] = &librarymodel.UserData{
		UserID: "u-2", ItemID: "it-2", PositionTicks: 250, IsFavorite: true,
	}

	rr := env.do(http.MethodGet, "/api/v1/libraries/lib-1/items?limit=10", "", userClaims())
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d, body: %s", rr.Code, rr.Body.String())
	}

	data, _ := libDecodeData(t, rr).(map[string]any)
	items, _ := data["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("items: got %d want 3", len(items))
	}

	// it-1: watched at 100%
	got1, _ := items[0].(map[string]any)
	ud1, ok := got1["user_data"].(map[string]any)
	if !ok {
		t.Fatalf("it-1 missing user_data: %v", got1)
	}
	if ud1["played"] != true {
		t.Errorf("it-1 played: %v", ud1["played"])
	}
	prog1, _ := ud1["progress"].(map[string]any)
	if prog1["percentage"] != 100.0 {
		t.Errorf("it-1 percentage: %v", prog1["percentage"])
	}

	// it-2: in progress at 25%, favorite
	got2, _ := items[1].(map[string]any)
	ud2, _ := got2["user_data"].(map[string]any)
	if ud2["is_favorite"] != true {
		t.Errorf("it-2 is_favorite: %v", ud2["is_favorite"])
	}
	prog2, _ := ud2["progress"].(map[string]any)
	if prog2["percentage"] != 25.0 {
		t.Errorf("it-2 percentage: %v", prog2["percentage"])
	}

	// it-3: no row → user_data must be absent (not null) so the JSON
	// payload stays compact.
	got3, _ := items[2].(map[string]any)
	if _, present := got3["user_data"]; present {
		t.Errorf("it-3 should not have user_data, got: %v", got3["user_data"])
	}
}

func TestLibraryHandler_Items_OmitsUserDataWhenAnonymous(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.listItemsFn = func(_ context.Context, _ librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
		return []*librarymodel.Item{{ID: "it-1", DurationTicks: 1_000}}, 1, nil
	}
	env.userData.data["u-2:it-1"] = &librarymodel.UserData{UserID: "u-2", ItemID: "it-1", Completed: true}

	// No claims attached — this exercises the listing endpoint pre-auth
	// (chi route exists, real wiring requires middleware) and asserts we
	// don't leak another user's state to anonymous callers.
	rr := env.do(http.MethodGet, "/api/v1/libraries/lib-1/items?limit=10", "", nil)
	data, _ := libDecodeData(t, rr).(map[string]any)
	items, _ := data["items"].([]any)
	got, _ := items[0].(map[string]any)
	if _, present := got["user_data"]; present {
		t.Errorf("anonymous response should not include user_data: %v", got)
	}
}

// Items con service error genérico debe rendir 500 (no 200 con lista
// vacía). Si el repo subyacente falla, el cliente necesita ver el fallo
// para que el retry/back-off del frontend (TanStack Query) reaccione,
// en vez de cachear una página "sin items" que en realidad es un error.
func TestLibraryHandler_Items_ServiceError_500(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.listItemsFn = func(_ context.Context, _ librarymodel.ItemFilter) ([]*librarymodel.Item, int, error) {
		return nil, 0, errors.New("db: query timeout")
	}
	rr := env.do(http.MethodGet, "/api/v1/libraries/lib-1/items", "", nil)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d want 500", rr.Code)
	}
}

// ─── LatestItems ────────────────────────────────────────────────────────────

func TestLibraryHandler_LatestItems_RespectsQueryParams(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	var gotLib, gotType string
	var gotLimit int
	env.svc.latestFn = func(_ context.Context, libraryID, itemType string, limit int) ([]*librarymodel.Item, error) {
		gotLib, gotType, gotLimit = libraryID, itemType, limit
		return []*librarymodel.Item{{ID: "it-1"}, {ID: "it-2"}}, nil
	}
	rr := env.do(http.MethodGet, "/api/v1/libraries/latest-items?library_id=lib-1&type=movie&limit=5", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status: %d", rr.Code)
	}
	if gotLib != "lib-1" || gotType != "movie" || gotLimit != 5 {
		t.Errorf("params: lib=%q type=%q limit=%d", gotLib, gotType, gotLimit)
	}
	data, _ := libDecodeData(t, rr).(map[string]any)
	if data["total"] != float64(2) {
		t.Errorf("total: %v", data["total"])
	}
}

// type=title sin biblioteca mira en las que ve la persona; sin ninguna no
// pregunta (una lista vacía serían todas).
func TestLibraryHandler_LatestItems_Titles(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	var libs []*librarymodel.Library
	env.svc.listForUserFn = func(context.Context, string) ([]*librarymodel.Library, error) { return libs, nil }
	var got []string
	calls := 0
	env.svc.latestTitlesFn = func(ids []string, movies bool, _ string) ([]*librarymodel.LatestTitle, error) {
		got = ids
		calls++
		if !movies {
			t.Error("sin películas")
		}
		return []*librarymodel.LatestTitle{{Item: librarymodel.Item{ID: "s", Type: "series"}, NewEpisodesCount: 3}}, nil
	}

	env.do(http.MethodGet, "/api/v1/libraries/latest-items?type=title", "", userClaims())
	if calls != 0 {
		t.Fatalf("sin bibliotecas preguntó por %v", got)
	}
	libs = []*librarymodel.Library{{ID: "a"}, {ID: "b"}}
	rr := env.do(http.MethodGet, "/api/v1/libraries/latest-items?type=title", "", userClaims())
	if strings.Join(got, ",") != "a,b" {
		t.Errorf("bibliotecas: %v", got)
	}
	if !strings.Contains(rr.Body.String(), `"new_episodes_count":3`) {
		t.Errorf("cuerpo: %s", rr.Body.String())
	}
}

func TestLibraryHandler_LatestItems_ServiceError_500(t *testing.T) {
	t.Parallel()
	env := newLibTestEnv(t)
	env.svc.latestFn = func(_ context.Context, _, _ string, _ int) ([]*librarymodel.Item, error) {
		return nil, errors.New("db: unavailable")
	}
	rr := env.do(http.MethodGet, "/api/v1/libraries/latest-items?library_id=lib-1&type=movie", "", nil)
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d want 500", rr.Code)
	}
}

// ─── Small filesystem helpers for Browse tests ──────────────────────────────

func createDir(root, name string) error {
	return os.MkdirAll(filepath.Join(root, name), 0o755)
}

func createFile(root, name string) error {
	return os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644)
}
