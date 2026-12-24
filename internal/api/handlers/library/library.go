package libhandler

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	authmodel "hubplay/internal/auth/model"
	"hubplay/internal/iptv"
	"hubplay/internal/library"
	librarymodel "hubplay/internal/library/model"
)

// libraryOps es el contrato mínimo que LibraryHandler necesita del
// library service. 12 de 25 métodos — excluye ACL, personal IPTV y
// scan síncrono que sólo usan otros handlers. Cierra NN para este
// consumer.
type libraryOps interface {
	Create(ctx context.Context, req library.CreateRequest) (*librarymodel.Library, error)
	GetByID(ctx context.Context, id string) (*librarymodel.Library, error)
	List(ctx context.Context) ([]*librarymodel.Library, error)
	ListForUser(ctx context.Context, userID string) ([]*librarymodel.Library, error)
	UserHasAccess(ctx context.Context, userID, libraryID string) (bool, error)
	Update(ctx context.Context, id string, req library.UpdateRequest) (*librarymodel.Library, error)
	Delete(ctx context.Context, id string) error
	Scan(ctx context.Context, id string, refreshMetadata ...bool) error
	ListItems(ctx context.Context, filter librarymodel.ItemFilter) ([]*librarymodel.Item, int, error)
	LatestItems(ctx context.Context, libraryID string, itemType string, limit int, capRating string) ([]*librarymodel.Item, error)
	LatestTitles(ctx context.Context, libraryIDs []string, movies bool, limit int, capRating string) ([]*librarymodel.LatestTitle, error)
	ItemCount(ctx context.Context, libraryID string) (int, error)
	ListGenres(ctx context.Context, itemType string) ([]librarymodel.GenreCount, error)
}

// userProfileLookup es el contrato mínimo para los handlers que sólo
// necesitan resolver el content-rating cap del caller (GetByID).
// Compartido por LibraryHandler, ItemDetailHandler, SearchHandler,
// HomeHandler. 1 de 14 métodos de handlers.UserService.
type userProfileLookup interface {
	GetByID(ctx context.Context, id string) (*authmodel.User, error)
}

type LibraryHandler struct {
	lib      libraryOps
	images   handlers.ImageRepository
	metadata handlers.MetadataRepository
	userData handlers.UserDataRepository
	users    userProfileLookup
	audit    handlers.AuditEmitter
	logger   *slog.Logger
}

func NewLibraryHandler(lib libraryOps, images handlers.ImageRepository, metadata handlers.MetadataRepository, userData handlers.UserDataRepository, users userProfileLookup, audit handlers.AuditEmitter, logger *slog.Logger) *LibraryHandler {
	return &LibraryHandler{lib: lib, images: images, metadata: metadata, userData: userData, users: users, audit: audit, logger: logger}
}

func (h *LibraryHandler) auditEmit() handlers.AuditEmitter {
	if h.audit != nil {
		return h.audit
	}
	return handlers.NoopAudit{}
}

// callerCapRating resolves the authenticated user's content cap, or
// "" when no caller is attached / no cap is set / a lookup error
// happens. Used by browse + latest handlers to gate the result set.
func (h *LibraryHandler) callerCapRating(ctx context.Context) string {
	if h.users == nil {
		return ""
	}
	claims := auth.GetClaims(ctx)
	if claims == nil {
		return ""
	}
	u, err := h.users.GetByID(ctx, claims.UserID)
	if err != nil || u == nil {
		return ""
	}
	return u.MaxContentRating
}

// authorizeLibrary enforces the per-library ACL for the authenticated
// caller. Admins pass; non-admins must have an explicit/implicit grant;
// ACL-lookup errors fail closed. Requests without claims pass through —
// the auth middleware guarantees claims in production, so a claim-less
// request only ever happens in a test rig (mirrors callerCapRating's
// nil-claims handling). On denial the caller must 404 (don't leak that
// the library exists).
func (h *LibraryHandler) authorizeLibrary(r *http.Request, libraryID string) bool {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		return true
	}
	if claims.Role == "admin" {
		return true
	}
	ok, err := h.lib.UserHasAccess(r.Context(), claims.UserID, libraryID)
	if err != nil {
		h.logger.Error("library access check failed",
			"user", claims.UserID, "library", libraryID, "error", err)
		return false
	}
	return ok
}

// accessibleLibraryIDs returns the library IDs the caller may read, and
// unrestricted=true when no filtering should be applied (admin, or a
// claim-less test rig). Used by the cross-library list endpoints to
// scope results to the caller's grants. An empty, non-nil slice with
// unrestricted=false means "no access to anything".
func (h *LibraryHandler) accessibleLibraryIDs(r *http.Request) (ids []string, unrestricted bool) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		return nil, true
	}
	if claims.Role == "admin" {
		return nil, true
	}
	libs, err := h.lib.ListForUser(r.Context(), claims.UserID)
	if err != nil {
		h.logger.Error("list accessible libraries failed", "user", claims.UserID, "error", err)
		return []string{}, false
	}
	ids = make([]string, len(libs))
	for i, l := range libs {
		ids[i] = l.ID
	}
	return ids, false
}

func (h *LibraryHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req library.CreateRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}

	lib, err := h.lib.Create(r.Context(), req)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogLibraryCreated(r.Context(), r, lib.ID, lib.Name, lib.ContentType)

	handlers.RespondData(w, http.StatusCreated, libraryResponse(lib, true))
}

func (h *LibraryHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())

	var libs []*librarymodel.Library
	var err error

	if claims != nil && claims.Role == "admin" {
		libs, err = h.lib.List(r.Context())
	} else if claims != nil {
		libs, err = h.lib.ListForUser(r.Context(), claims.UserID)
	} else {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	// Solo la administración pide también las listas de TV desactivadas.
	if r.URL.Query().Get("include_disabled") != "true" {
		libs = slices.DeleteFunc(libs, func(lib *librarymodel.Library) bool { return lib.Disabled })
	}
	// La web y la app enseñan los canales en el orden de las bibliotecas.
	iptv.SortLiveTVLibraries(libs)
	items := make([]map[string]any, len(libs))
	for i, lib := range libs {
		resp := libraryResponse(lib, claims.Role == "admin")
		count, _ := h.lib.ItemCount(r.Context(), lib.ID)
		resp["item_count"] = count
		items[i] = resp
	}

	handlers.RespondData(w, http.StatusOK, items)
}

func (h *LibraryHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if !h.authorizeLibrary(r, id) {
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "library not found")
		return
	}
	lib, err := h.lib.GetByID(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	count, _ := h.lib.ItemCount(r.Context(), id)

	claims := auth.GetClaims(r.Context())
	resp := libraryResponse(lib, claims != nil && claims.Role == "admin")
	resp["item_count"] = count
	handlers.RespondData(w, http.StatusOK, resp)
}

func (h *LibraryHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}

	var req library.UpdateRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}

	lib, err := h.lib.Update(r.Context(), id, req)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	handlers.RespondData(w, http.StatusOK, libraryResponse(lib, true))
}

func (h *LibraryHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	// Capturamos nombre pre-delete para el audit.
	var name string
	if lib, err := h.lib.GetByID(r.Context(), id); err == nil {
		name = lib.Name
	}
	if err := h.lib.Delete(r.Context(), id); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogLibraryDeleted(r.Context(), r, id, name)
	w.WriteHeader(http.StatusNoContent)
}

func (h *LibraryHandler) Scan(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	refreshMeta := r.URL.Query().Get("refresh_metadata") == "true"
	if err := h.lib.Scan(r.Context(), id, refreshMeta); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	h.auditEmit().LogLibraryScanStarted(r.Context(), r, id)
	handlers.RespondJSON(w, http.StatusAccepted, map[string]any{
		"data": map[string]any{"status": "scanning", "library_id": id},
	})
}

// libraryResponse: la fuente IPTV solo se enseña a los admin (admin=true);
// las URLs de las listas suelen llevar el usuario y la clave dentro. La
// contraseña de Xtream no se devuelve a nadie.
func libraryResponse(lib *librarymodel.Library, admin bool) map[string]any {
	// Check which paths are accessible
	pathStatus := make([]map[string]any, len(lib.Paths))
	for i, p := range lib.Paths {
		_, err := os.Stat(p)
		pathStatus[i] = map[string]any{
			"path":       p,
			"accessible": err == nil,
		}
	}

	resp := map[string]any{
		"id":              lib.ID,
		"name":            lib.Name,
		"content_type":    lib.ContentType,
		"scan_mode":       lib.ScanMode,
		"paths":           lib.Paths,
		"path_status":     pathStatus,
		"created_at":      lib.CreatedAt,
		"updated_at":      lib.UpdatedAt,
		"language_filter": splitLanguageFilter(lib.LanguageFilter),
		"tls_insecure":    lib.TLSInsecure,
	}
	if lib.ContentType == "livetv" {
		resp["source_type"] = lib.SourceType
		resp["disabled"] = lib.Disabled
	}
	if admin {
		resp["m3u_url"] = lib.M3UURL
		resp["epg_url"] = lib.EPGURL
		resp["user_agent"] = lib.SourceUserAgent
		switch lib.SourceType {
		case librarymodel.SourceXtream:
			resp["base_url"] = lib.SourceURL
			resp["username"] = lib.SourceUsername
			resp["xtream_format"] = lib.XtreamFormat
			resp["xtream_vod"] = lib.XtreamVOD
		case librarymodel.SourceHDHomeRun:
			resp["tuner_url"] = lib.SourceURL
		}
	}
	return resp
}

// splitLanguageFilter inverts library.normaliseLanguageFilter for the
// wire: the column stores "es,en" and the JSON contract is a string
// array. Empty column → empty array (never null) so the frontend can
// dispatch on `length === 0` without optional-chaining.
func splitLanguageFilter(stored string) []string {
	if stored == "" {
		return []string{}
	}
	parts := strings.Split(stored, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// itemSummaryResponse was moved to the root handlers package as
// handlers.ItemSummaryResponse. Callers in this package reference it
// via the qualified name.

// sensitiveBrowsePaths are system directories that should not be browsable.
var sensitiveBrowsePaths = []string{
	"/etc", "/proc", "/sys", "/dev", "/boot", "/root",
	"/var/run", "/var/log", "/run", "/sbin", "/usr/sbin",
}

// isSensitiveBrowsePath returns true if the path is inside a sensitive system directory.
func isSensitiveBrowsePath(absPath string) bool {
	cleaned := filepath.Clean(absPath)
	for _, sp := range sensitiveBrowsePaths {
		if cleaned == sp || strings.HasPrefix(cleaned, sp+"/") {
			return true
		}
	}
	return false
}
