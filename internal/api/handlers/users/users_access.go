package users

import (
	"encoding/json"
	"net/http"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/library"
)

type updateAccessRequest struct {
	// Duration of access in days. 0 (or absent) = clear deadline =
	// permanent access. Server computes ExpiresAt as now + days.
	// Frontend sends one of {1, 3, 7, 30, 90, 365} or 0; server
	// trusts the value (no enum to maintain in two places).
	DurationDays int `json:"duration_days"`
}

// SetAccess writes a temporary-access window or clears it for
// permanent access. duration_days=0 → NULL deadline (permanent);
// any positive integer is taken as "now + N days". Admin-only.
//
// The primary admin is locked out of this surface for the same
// reason as Delete + SetActive: a sibling admin could otherwise
// time-bomb the deploy owner.
func (h *UserHandler) SetAccess(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if primaryID, _ := h.users.PrimaryAdminID(r.Context()); primaryID != "" && primaryID == id {
		handlers.RespondError(w, r, http.StatusForbidden, "PRIMARY_ADMIN_LOCKED",
			"the primary admin's access window cannot be changed")
		return
	}
	var req updateAccessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if req.DurationDays < 0 {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "duration_days must be non-negative")
		return
	}
	var expiresAt *time.Time
	if req.DurationDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.DurationDays) * 24 * time.Hour)
		expiresAt = &t
	}
	if err := h.users.SetAccessExpiresAt(r.Context(), id, expiresAt); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type updateUploadRequest struct {
	CanUpload  bool  `json:"can_upload"`
	QuotaBytes int64 `json:"quota_bytes"`
}

// SetUpload da o quita permiso para subir y fija el espacio. El propietario
// sube sin límite y no lo necesita.
func (h *UserHandler) SetUpload(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	var req updateUploadRequest
	if err := handlers.DecodeJSON(w, r, &req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	if err := h.users.SetUpload(r.Context(), id, req.CanUpload, req.QuotaBytes); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetLibraryAccess returns the library_ids the user has explicit grants
// for. Admin-only. Profile ids are normalised to their parent before the
// lookup — library_access never points at a profile, so asking for a
// profile's grants returns the parent's set (which is what the profile
// actually inherits at runtime).
func (h *UserHandler) GetLibraryAccess(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if h.libraries == nil {
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "UNAVAILABLE",
			"library access surface is not wired in this deployment")
		return
	}
	target, err := h.users.GetByID(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	ownerID := target.ID
	if target.ParentUserID != "" {
		ownerID = target.ParentUserID
	}
	libraryIDs, err := h.libraries.ListAccessByUser(r.Context(), ownerID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if libraryIDs == nil {
		libraryIDs = []string{}
	}
	handlers.RespondJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"user_id":      id,
			"owner_id":     ownerID,
			"library_ids":  libraryIDs,
			"is_inherited": ownerID != id,
		},
	})
}

type updateLibraryAccessRequest struct {
	// LibraryIDs is the full desired set of grants. Empty/null clears
	// every grant. The handler performs a transactional diff against
	// the current set, so duplicate entries are deduplicated.
	LibraryIDs []string `json:"library_ids"`
}

// SetLibraryAccess replaces the user's library_access grant set in one
// idempotent PUT. Admin-only. The target MUST be a top-level user
// (parent_user_id == ""): grants for profiles belong to the parent, so
// the endpoint rejects profile ids with 400 instead of silently
// re-targeting (which would surprise the admin when the profile got
// access through a sibling later). Unknown library_ids also 400.
func (h *UserHandler) SetLibraryAccess(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if h.libraries == nil {
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "UNAVAILABLE",
			"library access surface is not wired in this deployment")
		return
	}
	var req updateLibraryAccessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	target, err := h.users.GetByID(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if target.ParentUserID != "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR",
			"library access grants must target the top-level account, not a profile")
		return
	}
	// Dedupe + validate. Doing this before touching the repo keeps a
	// half-applied state impossible: either every library_id checks out
	// and the tx-backed ReplaceAccess commits, or nothing changes.
	seen := make(map[string]struct{}, len(req.LibraryIDs))
	cleaned := make([]string, 0, len(req.LibraryIDs))
	for _, libID := range req.LibraryIDs {
		if libID == "" {
			handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR",
				"library_ids must not contain empty values")
			return
		}
		if _, dup := seen[libID]; dup {
			continue
		}
		seen[libID] = struct{}{}
		if _, err := h.libraries.GetByID(r.Context(), libID); err != nil {
			handlers.HandleServiceError(w, r, err)
			return
		}
		cleaned = append(cleaned, libID)
	}
	if err := h.libraries.ReplaceAccess(r.Context(), target.ID, cleaned); err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// createPersonalIPTVRequest is the body for POST
// /admin/users/{id}/iptv-libraries. All livetv-specific fields from
// the generic create-library payload are accepted; non-livetv knobs
// (paths, scan_mode, content_type) are ignored because the service
// forces them to the personal-IPTV shape.
type createPersonalIPTVRequest struct {
	Name string `json:"name"`
	library.SourceFields
	M3UURL         string   `json:"m3u_url"`
	EPGURL         string   `json:"epg_url,omitempty"`
	LanguageFilter []string `json:"language_filter,omitempty"`
	TLSInsecure    bool     `json:"tls_insecure,omitempty"`
}

// CreatePersonalIPTV creates a livetv library scoped to the target
// user (the only non-admin grant) in a single transaction. Admin
// only. The target MUST be a top-level user — profile ids return
// 400 because library_access never points at a profile (ADR-014);
// the admin can still hand a profile member an IPTV list by
// targeting the household's top-level user.
func (h *UserHandler) CreatePersonalIPTV(w http.ResponseWriter, r *http.Request) {
	id := handlers.RequireParam(w, r, "id")
	if id == "" {
		return
	}
	if h.libraries == nil {
		handlers.RespondError(w, r, http.StatusServiceUnavailable, "UNAVAILABLE",
			"library access surface is not wired in this deployment")
		return
	}
	var req createPersonalIPTVRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_JSON", "invalid or malformed JSON body")
		return
	}
	target, err := h.users.GetByID(r.Context(), id)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if target.ParentUserID != "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR",
			"personal iptv libraries must target the top-level account, not a profile")
		return
	}
	lib, err := h.libraries.CreatePersonalIPTV(r.Context(), target.ID, library.CreateRequest{
		Name:           req.Name,
		M3UURL:         req.M3UURL,
		EPGURL:         req.EPGURL,
		LanguageFilter: req.LanguageFilter,
		TLSInsecure:    req.TLSInsecure,
		SourceFields:   req.SourceFields,
	})
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	handlers.RespondJSON(w, http.StatusCreated, map[string]any{
		"data": map[string]any{
			"id":              lib.ID,
			"name":            lib.Name,
			"content_type":    lib.ContentType,
			"source_type":     lib.SourceType,
			"m3u_url":         lib.M3UURL,
			"epg_url":         lib.EPGURL,
			"language_filter": lib.LanguageFilter,
			"tls_insecure":    lib.TLSInsecure,
			"owner_user_id":   target.ID,
			"created_at":      lib.CreatedAt,
		},
	})
}
