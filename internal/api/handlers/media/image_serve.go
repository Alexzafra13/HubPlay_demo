package media

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"hubplay/internal/api/handlers"
	"hubplay/internal/imaging"
)

// ServeFile serves a locally stored image by its ID.
// Supports an optional "w" query parameter for thumbnail generation (e.g. ?w=300).
//
// Security:
//   - readPathMapping enforces UUID-shaped imageIDs at the pathmap layer.
//   - Before passing any path to http.ServeFile we verify that it resolves
//     inside h.imageDir. Defense in depth against a poisoned mapping file.
func (h *ImageHandler) ServeFile(w http.ResponseWriter, r *http.Request) {
	imageID := handlers.RequireParam(w, r, "id")
	if imageID == "" {
		return
	}
	h.ServeImageByID(w, r, imageID)
}

// ServeImageByID serves the bytes for the given image id with the
// same caching, thumbnail and safety semantics as ServeFile, but
// without requiring chi.URLParam(r, "id"). Federation poster handlers
// reuse this entry point: they resolve item → primary image id under
// the federation auth + share gates, then delegate the actual file
// serving so the cache headers and thumb generation logic stay in
// one place.
func (h *ImageHandler) ServeImageByID(w http.ResponseWriter, r *http.Request, imageID string) {
	localPath := h.readPathMapping(imageID)
	if localPath == "" {
		// No path-mapping entry → no on-disk file. Every image since
		// the scanner-downloads-artwork commit lives at a local
		// path; an empty pathmap result means the caller asked for
		// something that doesn't exist (or never finished writing).
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "image file not found")
		return
	}

	if !h.isUnderImageDir(localPath) {
		// Debug y no Warn: ServeImage es hot-path (cada miniatura del grid es
		// un GET); si una entrada del pathmap está corrupta, generaría Warn
		// en cada request al mismo id.
		h.logger.Debug("pathmap points outside imageDir — ignoring", "image_id", imageID, "path", localPath)
		handlers.RespondError(w, r, http.StatusNotFound, "NOT_FOUND", "image file not found")
		return
	}

	// Images are content-addressed: the row id is a UUID assigned at
	// ingest, the on-disk content is hashed before save, and a row is
	// never overwritten — a re-scan of the same source produces a new
	// row id. So the strongest possible ETag is the row id itself
	// (plus the `w` param when a thumbnail variant is in play, which
	// is a different byte stream at the same id).
	//
	// This makes the cache validation a pure-header round-trip: a
	// client with `If-None-Match: "<id>"` gets a 304 with zero bytes
	// transferred, regardless of whether http.ServeFile would have
	// re-stat'd the file or not.
	wParam := r.URL.Query().Get("w")
	etag := strongImageETag(imageID, wParam)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", handlers.CacheControlImage)
	if match := r.Header.Get("If-None-Match"); match != "" && etagMatches(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	// Check for thumbnail width request.
	if wParam != "" {
		maxWidth, err := strconv.Atoi(wParam)
		if err == nil && maxWidth > 0 && maxWidth < 4096 {
			thumbDir := filepath.Join(h.imageDir, ".thumbnails")
			thumbPath := filepath.Join(thumbDir, fmt.Sprintf("%s_w%d%s%s", imageID, maxWidth, thumbVariant, filepath.Ext(localPath)))
			if !h.isUnderImageDir(thumbPath) {
				// imageID was UUID-valid so this should not happen, but be safe.
				// Debug por la misma razón que el pathmap check de arriba (hot-path).
				h.logger.Debug("thumbnail path escaped imageDir", "image_id", imageID)
				http.ServeFile(w, r, localPath)
				return
			}
			// Serve cached thumbnail if it exists.
			if _, err := os.Stat(thumbPath); err != nil {
				// Generate the thumbnail.
				if genErr := imaging.GenerateThumbnail(localPath, thumbPath, maxWidth); genErr != nil {
					// Debug: si el resizer falla persistente generaría un Warn por
					// GET de miniatura → saturación. El fallback a original cubre.
					h.logger.Debug("failed to generate thumbnail, serving original",
						"image_id", imageID, "width", maxWidth, "error", genErr)
					http.ServeFile(w, r, localPath)
					return
				}
			}
			http.ServeFile(w, r, thumbPath)
			return
		}
	}

	http.ServeFile(w, r, localPath)
}

// thumbVariant versiona las miniaturas generadas por ?w=N. Va en el
// nombre del fichero cacheado y en el ETag: al cambiar el resampler
// (vecino más cercano → Catmull-Rom, 2026-09) las miniaturas viejas de
// `.thumbnails/` quedan huérfanas en vez de servirse, y los clientes con
// `If-None-Match` del ETag anterior reciben 200 con bytes nuevos en vez
// de un 304 que perpetuaría la versión pixelada. Súbelo si vuelve a
// cambiar la forma de generar la miniatura.
const thumbVariant = "_r2"

// strongImageETag returns the quoted ETag for an image variant.
// Content-addressed so id+w (+ thumbVariant) is enough — no mtime dance.
func strongImageETag(imageID, wParam string) string {
	if wParam == "" {
		return `"` + imageID + `"`
	}
	return `"` + imageID + ":w" + wParam + thumbVariant + `"`
}

// etagMatches handles `If-None-Match` semantics: a single quoted
// value, the wildcard `*`, or a comma-separated list. Strong vs weak
// (`W/`) prefix is normalised away — for content-addressed images
// the distinction is meaningless.
func etagMatches(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "*" {
		return true
	}
	for _, candidate := range strings.Split(ifNoneMatch, ",") {
		candidate = strings.TrimSpace(candidate)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}
