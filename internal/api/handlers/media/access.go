package media

import (
	"context"
	"log/slog"
	"net/http"

	"hubplay/internal/api/handlers"
	"hubplay/internal/auth"
	librarymodel "hubplay/internal/library/model"
)

// LibraryACL: qué puede ver el usuario, item a item y en listas que cruzan
// bibliotecas. La cumple library.Service; nil (tests) no filtra.
type LibraryACL interface {
	handlers.ItemVisibility
	ListForUser(ctx context.Context, userID string) ([]*librarymodel.Library, error)
}

// authorizeItem responde 404 si quien pide no puede ver el item.
func authorizeItem(w http.ResponseWriter, r *http.Request, access handlers.ItemVisibility, logger *slog.Logger, itemID string) bool {
	if access == nil || handlers.CanSeeItem(r, access, logger, itemID) {
		return true
	}
	handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "item not found")
	return false
}

// accessibleLibraryIDs returns the library IDs the caller may read, and
// unrestricted=true when no filtering should apply (nil ACL test rig,
// claim-less request, or admin). A non-nil empty slice with
// unrestricted=false means "no access to anything" — the caller should
// short-circuit to an empty result rather than run an unscoped query.
func accessibleLibraryIDs(r *http.Request, access LibraryACL, logger *slog.Logger) (ids []string, unrestricted bool) {
	if access == nil {
		return nil, true
	}
	claims := auth.GetClaims(r.Context())
	if claims == nil {
		return nil, true
	}
	if claims.Role == "admin" {
		return nil, true
	}
	libs, err := access.ListForUser(r.Context(), claims.UserID)
	if err != nil {
		if logger != nil {
			logger.Error("list accessible libraries failed", "user", claims.UserID, "error", err)
		}
		return []string{}, false
	}
	ids = make([]string, len(libs))
	for i, l := range libs {
		ids[i] = l.ID
	}
	return ids, false
}

// viewerID: el usuario de la petición, "" sin sesión (no ve nada).
func viewerID(r *http.Request) string {
	if claims := auth.GetClaims(r.Context()); claims != nil {
		return claims.UserID
	}
	return ""
}
