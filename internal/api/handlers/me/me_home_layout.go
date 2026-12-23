package me

import (
	"context"
	"encoding/json"
	"net/http"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	librarymodel "hubplay/internal/library/model"
)

// homeLayoutKey is the well-known user_preferences row that stores
// the user's home layout JSON. One key per user; the value is the
// full HomeLayout struct serialised.
const homeLayoutKey = "home_layout"

// HomeLayout is the document persisted under home_layout for one
// user. Versioned so a future schema change can detect old payloads
// and migrate them in-place rather than wiping every user's setup.
type HomeLayout struct {
	Version  int           `json:"version"`
	Sections []HomeSection `json:"sections"`
}

// HomeSection is one rail in the user's home page. The same shape is
// used both on the wire and in storage. `LibraryID` is set only when
// `Type == "latest_in_library"`; for global rails (continue_watching,
// trending, live_now, next_up) it is empty.
//
// `LibraryName` is computed server-side on GET (so the client
// renders the rail title without a second round-trip when a library
// is renamed) and ignored on PUT (read-only).
type HomeSection struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	LibraryID   string `json:"library_id,omitempty"`
	LibraryName string `json:"library_name,omitempty"`
	// Key: qué fila online ("trending" de los catálogos o
	// "<addon>/<tipo>/<id>" de una lista). Las conoce la web: el servidor
	// las guarda tal cual.
	Key     string `json:"key,omitempty"`
	Visible bool   `json:"visible"`
	// Unavailable: no puede tener nada (TV en directo sin canales): el
	// ajuste la enseña apagada y sin poder encenderla. Solo en GET.
	Unavailable bool `json:"unavailable,omitempty"`
}

// extraSections: las filas que antes iban fijas fuera del ajuste, en su
// orden de siempre. Se añaden a lo guardado si faltan.
var extraSections = []string{
	"because_you_watched", "recommended", "collections", "favorite_channels",
	"peer_continue_watching", "peer_recent",
}

// needsLiveTV: filas que sin una biblioteca de TV en directo no tienen nada.
func needsLiveTV(t string) bool { return t == "live_now" || t == "favorite_channels" }

// validSectionType returns true for any rail type the home renderer
// understands. PUTs containing unknown types are rejected at write
// time so the persisted layout stays a normal form the renderer can
// trust.
func validSectionType(t string) bool {
	switch t {
	case "continue_watching", "next_up", "trending", "live_now", "latest_in_library",
		"because_you_watched", "recommended", "collections", "favorite_channels",
		"peer_continue_watching", "peer_recent", "online_rail", "online_list":
		return true
	default:
		return false
	}
}

// ─── GET /me/home/layout ─────────────────────────────────────────────

// GetLayout returns the caller's home layout. If the user has never
// saved a layout, generate a sensible default from their accessible
// libraries (movies/series get a "latest_in_library" rail each;
// livetv libraries don't, since the global "live_now" rail covers
// them). The default is NOT persisted — it stays implicit until the
// user actively customises and saves.
func (h *HomeHandler) GetLayout(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	libs, err := h.libs.ListForUser(r.Context(), claims.UserID)
	if err != nil {
		h.logger.Error("list libraries for layout", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load libraries")
		return
	}
	libByID := indexLibraries(libs)

	stored, err := h.loadStoredLayout(r.Context(), claims.UserID)
	if err != nil {
		h.logger.Error("load stored layout", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load layout")
		return
	}

	var layout HomeLayout
	if stored != nil {
		layout = *stored
		// Reconcile: drop sections whose library_id no longer exists
		// (deleted library) and append rails for newly added
		// libraries the user hasn't seen yet, defaulted to visible.
		// Same pattern Jellyfin uses — the user's manual ordering
		// for libraries they've already seen is preserved, new ones
		// just slot in at the end.
		layout.Sections = reconcileLayout(layout.Sections, libs)
	} else {
		layout = defaultLayout(libs)
	}

	// Resolve display names for every latest_in_library section so
	// the client can render rail titles without a second round-trip.
	live := hasLiveTV(libs)
	for i := range layout.Sections {
		if layout.Sections[i].Type == "latest_in_library" {
			if lib, ok := libByID[layout.Sections[i].LibraryID]; ok {
				layout.Sections[i].LibraryName = lib.Name
			}
		}
		if needsLiveTV(layout.Sections[i].Type) && !live {
			layout.Sections[i].Unavailable = true
		}
	}

	handlers.RespondData(w, http.StatusOK, layout)
}

// ─── PUT /me/home/layout ─────────────────────────────────────────────

// PutLayout persists the caller's home layout. Sections with
// unknown types are dropped; latest_in_library sections referencing
// libraries the user can't see are dropped (defence in depth — the
// handler doesn't need to trust the client's view of access).
// Returns the persisted, normalised layout so the client can rehydrate
// without a follow-up GET.
func (h *HomeHandler) PutLayout(w http.ResponseWriter, r *http.Request) {
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		handlers.RespondError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}

	var body HomeLayout
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid JSON body")
		return
	}

	libs, err := h.libs.ListForUser(r.Context(), claims.UserID)
	if err != nil {
		h.logger.Error("list libraries for layout put", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to load libraries")
		return
	}
	libByID := indexLibraries(libs)

	cleaned := make([]HomeSection, 0, len(body.Sections))
	for _, s := range body.Sections {
		if !validSectionType(s.Type) {
			continue
		}
		if s.Type == "latest_in_library" {
			if _, ok := libByID[s.LibraryID]; !ok {
				continue
			}
		}
		if (s.Type == "online_rail" || s.Type == "online_list") && (s.Key == "" || len(s.Key) > 300) {
			continue
		}
		// LibraryName y Unavailable son del servidor: lo que mande la web
		// no vale.
		s.LibraryName, s.Unavailable = "", false
		// IDs are required so the frontend can key drag-reorder
		// stably; synthesise one if missing.
		if s.ID == "" {
			s.ID = synthSectionID(s)
		}
		cleaned = append(cleaned, s)
	}

	persist := HomeLayout{Version: 1, Sections: cleaned}
	raw, err := json.Marshal(persist)
	if err != nil {
		h.logger.Error("marshal layout", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to encode layout")
		return
	}
	if _, err := h.prefs.Set(r.Context(), claims.UserID, homeLayoutKey, string(raw)); err != nil {
		h.logger.Error("save layout", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to save layout")
		return
	}

	// Echo back with library names resolved, same as GET.
	live := hasLiveTV(libs)
	for i := range persist.Sections {
		if persist.Sections[i].Type == "latest_in_library" {
			if lib, ok := libByID[persist.Sections[i].LibraryID]; ok {
				persist.Sections[i].LibraryName = lib.Name
			}
		}
		persist.Sections[i].Unavailable = needsLiveTV(persist.Sections[i].Type) && !live
	}
	handlers.RespondData(w, http.StatusOK, persist)
}

// ─── helpers ─────────────────────────────────────────────────────────

func (h *HomeHandler) loadStoredLayout(ctx context.Context, userID string) (*HomeLayout, error) {
	rows, err := h.prefs.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, p := range rows {
		if p.Key == homeLayoutKey {
			var layout HomeLayout
			if jerr := json.Unmarshal([]byte(p.Value), &layout); jerr != nil {
				// Corrupt payload → fall back to defaults rather
				// than failing the whole home page.
				return nil, nil //nolint:nilerr
			}
			return &layout, nil
		}
	}
	return nil, nil
}

func indexLibraries(libs []*librarymodel.Library) map[string]*librarymodel.Library {
	out := make(map[string]*librarymodel.Library, len(libs))
	for _, l := range libs {
		out[l.ID] = l
	}
	return out
}

// defaultLayout generates the home layout for a user who has never
// customised theirs. Order matches the most common Jellyfin /
// Plex web layout: continue → next-up → trending → live → catalog
// rails (one per non-livetv library).
func defaultLayout(libs []*librarymodel.Library) HomeLayout {
	sections := []HomeSection{
		{ID: "continue_watching", Type: "continue_watching", Visible: true},
		{ID: "next_up", Type: "next_up", Visible: true},
		{ID: "trending", Type: "trending", Visible: true},
	}

	// Live Now section only matters when there's at least one
	// livetv library; otherwise hide it from the default so an
	// empty rail doesn't render a stub.
	live := hasLiveTV(libs)
	sections = append(sections, HomeSection{
		ID: "live_now", Type: "live_now", Visible: live,
	})

	for _, l := range libs {
		if l.ContentType == "livetv" {
			continue
		}
		sections = append(sections, HomeSection{
			ID:        "latest_in_lib_" + l.ID,
			Type:      "latest_in_library",
			LibraryID: l.ID,
			Visible:   true,
		})
	}
	// Las filas online van aquí (las añade la web); luego las de siempre.
	sections = appendExtras(sections, live)
	return HomeLayout{Version: 1, Sections: sections}
}

func hasLiveTV(libs []*librarymodel.Library) bool {
	for _, l := range libs {
		if l.ContentType == "livetv" {
			return true
		}
	}
	return false
}

// appendExtras añade las filas de extraSections que falten.
func appendExtras(sections []HomeSection, live bool) []HomeSection {
	have := map[string]bool{}
	for _, s := range sections {
		have[s.Type] = true
	}
	for _, t := range extraSections {
		if !have[t] {
			sections = append(sections, HomeSection{ID: t, Type: t, Visible: !needsLiveTV(t) || live})
		}
	}
	return sections
}

// reconcileLayout merges a stored layout against the user's current
// library set. Sections referencing dead libraries get dropped;
// libraries that have no section yet get appended (visible by
// default), preserving the user's manual order for everything else.
func reconcileLayout(stored []HomeSection, libs []*librarymodel.Library) []HomeSection {
	libByID := indexLibraries(libs)
	seenLib := make(map[string]bool, len(stored))

	out := make([]HomeSection, 0, len(stored))
	for _, s := range stored {
		if !validSectionType(s.Type) {
			continue
		}
		if s.Type == "latest_in_library" {
			if _, ok := libByID[s.LibraryID]; !ok {
				continue
			}
			seenLib[s.LibraryID] = true
		}
		out = append(out, s)
	}

	for _, l := range libs {
		if l.ContentType == "livetv" || seenLib[l.ID] {
			continue
		}
		out = append(out, HomeSection{
			ID:        "latest_in_lib_" + l.ID,
			Type:      "latest_in_library",
			LibraryID: l.ID,
			Visible:   true,
		})
	}
	return appendExtras(out, hasLiveTV(libs))
}

// synthSectionID generates a stable id for a section that arrived
// without one. Kept deterministic so the same logical section gets
// the same id across PUTs.
func synthSectionID(s HomeSection) string {
	if s.Type == "latest_in_library" {
		return "latest_in_lib_" + s.LibraryID
	}
	if s.Type == "online_rail" || s.Type == "online_list" {
		return "online:" + s.Key
	}
	return s.Type
}
