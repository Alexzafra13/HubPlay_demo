package media

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"hubplay/internal/api/handlers"
	"hubplay/internal/domain"
	"hubplay/internal/imaging"
	"hubplay/internal/imaging/pathmap"
	"hubplay/internal/provider"
)

type ImageHandler struct {
	images      handlers.ImageRepository
	externalIDs handlers.ExternalIDRepository
	items       handlers.ItemRepository
	providers   handlers.ProviderManager
	refresher   handlers.ImageRefreshService
	imageDir    string
	pathmap     *pathmap.Store
	audit       handlers.AuditEmitter
	logger      *slog.Logger
}

func NewImageHandler(
	images handlers.ImageRepository,
	externalIDs handlers.ExternalIDRepository,
	items handlers.ItemRepository,
	providers handlers.ProviderManager,
	refresher handlers.ImageRefreshService,
	imageDir string,
	audit handlers.AuditEmitter,
	logger *slog.Logger,
) *ImageHandler {
	return &ImageHandler{
		images:      images,
		externalIDs: externalIDs,
		items:       items,
		providers:   providers,
		refresher:   refresher,
		imageDir:    imageDir,
		pathmap:     pathmap.New(imageDir),
		audit:       audit,
		logger:      logger.With("handler", "images"),
	}
}

func (h *ImageHandler) auditEmit() handlers.AuditEmitter {
	if h.audit != nil {
		return h.audit
	}
	return handlers.NoopAudit{}
}

// List returns all images stored for an item.
func (h *ImageHandler) List(w http.ResponseWriter, r *http.Request) {
	itemID := handlers.RequireParam(w, r, "id")
	if itemID == "" {
		return
	}

	images, err := h.images.ListByItem(r.Context(), itemID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	data := make([]map[string]any, len(images))
	for i, img := range images {
		data[i] = imageResponse(img)
	}

	handlers.RespondData(w, http.StatusOK, data)
}

// Available queries all registered image providers for available images.
func (h *ImageHandler) Available(w http.ResponseWriter, r *http.Request) {
	itemID := handlers.RequireParam(w, r, "id")
	if itemID == "" {
		return
	}

	// Get external IDs for this item
	extIDs, err := h.externalIDs.ListByItem(r.Context(), itemID)
	if err != nil {
		h.logger.Error("failed to get external IDs", "item_id", itemID, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to get external IDs")
		return
	}

	if len(extIDs) == 0 {
		handlers.RespondData(w, http.StatusOK, []any{})
		return
	}

	// Build external ID map
	idMap := make(map[string]string, len(extIDs))
	for _, e := range extIDs {
		idMap[e.Provider] = e.ExternalID
	}

	// Determine item type
	item, err := h.items.GetByID(r.Context(), itemID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	itemType := provider.ItemMovie
	switch item.Type {
	case "series":
		itemType = provider.ItemSeries
	case "season":
		itemType = provider.ItemSeason
	case "episode":
		itemType = provider.ItemEpisode
	}

	// Fetch available images from providers
	results, err := h.providers.FetchImages(r.Context(), idMap, itemType)
	if err != nil {
		h.logger.Error("failed to fetch images from providers", "item_id", itemID, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to fetch images from providers")
		return
	}

	// Filter by type if query param provided
	filterType := r.URL.Query().Get("type")

	data := make([]map[string]any, 0, len(results))
	for _, img := range results {
		if filterType != "" && img.Type != filterType {
			continue
		}
		data = append(data, map[string]any{
			"url":      img.URL,
			"type":     img.Type,
			"language": img.Language,
			"width":    img.Width,
			"height":   img.Height,
			"score":    img.Score,
		})
	}

	handlers.RespondData(w, http.StatusOK, data)
}

// Select downloads an image from a URL and saves it locally, setting it as primary.
func (h *ImageHandler) Select(w http.ResponseWriter, r *http.Request) {
	itemID := handlers.RequireParam(w, r, "id")
	if itemID == "" {
		return
	}
	imgType := handlers.RequireParam(w, r, "type")
	if imgType == "" {
		return
	}

	if !imaging.IsSafePathSegment(itemID) {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "invalid item id")
		return
	}
	if !imaging.IsValidKind(imgType) {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "invalid image type")
		return
	}

	var body struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if err := handlers.DecodeJSON(w, r, &body); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "invalid request body")
		return
	}

	if body.URL == "" {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "url is required")
		return
	}

	// Download the image through the SSRF-safe client (blocks loopback/private
	// addresses, non-http(s) schemes, oversized bodies).
	imgData, contentType, err := imaging.SafeGet(body.URL, imaging.MaxUploadBytes, 30*time.Second)
	if err != nil {
		h.logger.Error("failed to download image", "url", body.URL, "error", err)
		handlers.RespondError(w, r, http.StatusBadGateway, "DOWNLOAD_FAILED", "failed to download image")
		return
	}
	if err := imaging.EnforceMaxPixels(imgData); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "image dimensions too large")
		return
	}

	img, err := h.persistManualImage(r, itemID, imgType, imgData, contentType, "local", body.Width, body.Height)
	if err != nil {
		h.logger.Error("failed to persist selected image", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to save image")
		return
	}
	h.auditEmit().LogArtworkChanged(r.Context(), r, "item_id", itemID, imgType)

	handlers.RespondData(w, http.StatusOK, imageResponse(img))
}

// Upload handles multipart file upload for custom images.
//
// Security:
//   - itemID is validated as a safe path segment (no traversal/separators).
//   - The real MIME type is sniffed from the body bytes; the multipart
//     Content-Type header is ignored for validation (clients can spoof it).
//   - Image dimensions are bounded via imaging.EnforceMaxPixels to block
//     decompression bombs before the blurhash/resize stages.
func (h *ImageHandler) Upload(w http.ResponseWriter, r *http.Request) {
	itemID := handlers.RequireParam(w, r, "id")
	if itemID == "" {
		return
	}
	imgType := handlers.RequireParam(w, r, "type")
	if imgType == "" {
		return
	}

	if !imaging.IsSafePathSegment(itemID) {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "invalid item id")
		return
	}
	if !imaging.IsValidKind(imgType) {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "invalid image type")
		return
	}

	if err := r.ParseMultipartForm(imaging.MaxUploadBytes); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "file too large (max 10MB)")
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "file field is required")
		return
	}
	defer file.Close() //nolint:errcheck

	// Cap the total read at MaxUploadBytes — ParseMultipartForm already limits
	// the on-disk spill but the in-memory copy is unbounded by default.
	imgData, err := io.ReadAll(io.LimitReader(file, imaging.MaxUploadBytes+1))
	if err != nil {
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to read file")
		return
	}
	if int64(len(imgData)) > imaging.MaxUploadBytes {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "file too large (max 10MB)")
		return
	}

	// Sniff the real content type from the bytes, never trust the client header.
	sniffed, _, _ := imaging.SniffContentType(bytes.NewReader(imgData))
	if !imaging.IsValidContentType(sniffed) {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "invalid file type (must be JPEG, PNG, or WebP)")
		return
	}

	// Reject oversized dimensions (decompression-bomb guard).
	if err := imaging.EnforceMaxPixels(imgData); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "image dimensions too large")
		return
	}

	// Width/height are 0 — the imaging pipeline doesn't need them and the
	// upload endpoint doesn't ask the client for dimensions (the file
	// IS the source of truth, decoding it would be redundant work).
	img, err := h.persistManualImage(r, itemID, imgType, imgData, sniffed, "upload", 0, 0)
	if err != nil {
		h.logger.Error("failed to persist uploaded image", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to save image")
		return
	}
	h.auditEmit().LogArtworkChanged(r.Context(), r, "item_id", itemID, imgType)

	handlers.RespondData(w, http.StatusOK, imageResponse(img))
}

// SetLocked toggles the manual-override lock on an image. The flag is
// honoured by the ImageRefresher (skips kinds with any locked image)
// so admins can pin curated artwork without the next refresh
// silently overwriting it. Body shape: `{"locked": true|false}`.
func (h *ImageHandler) SetLocked(w http.ResponseWriter, r *http.Request) {
	itemID := handlers.RequireParam(w, r, "id")
	if itemID == "" {
		return
	}
	imageID := handlers.RequireParam(w, r, "imageId")
	if imageID == "" {
		return
	}

	img, err := h.images.GetByID(r.Context(), imageID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}
	if img.ItemID != itemID {
		handlers.RespondAppError(w, r.Context(), domain.NewNotFound("image"))
		return
	}

	var body struct {
		Locked bool `json:"locked"`
	}
	if err := handlers.DecodeJSON(w, r, &body); err != nil {
		handlers.RespondError(w, r, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	if err := h.images.SetLocked(r.Context(), imageID, body.Locked); err != nil {
		h.logger.Error("failed to set lock", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to set lock")
		return
	}

	img.IsLocked = body.Locked
	handlers.RespondData(w, http.StatusOK, imageResponse(img))
}

// SetPrimary sets an existing image as the primary for its type.
func (h *ImageHandler) SetPrimary(w http.ResponseWriter, r *http.Request) {
	itemID := handlers.RequireParam(w, r, "id")
	if itemID == "" {
		return
	}
	imageID := handlers.RequireParam(w, r, "imageId")
	if imageID == "" {
		return
	}

	img, err := h.images.GetByID(r.Context(), imageID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	if img.ItemID != itemID {
		handlers.RespondAppError(w, r.Context(), domain.NewNotFound("image"))
		return
	}

	if err := h.images.SetPrimary(r.Context(), itemID, img.Type, imageID); err != nil {
		h.logger.Error("failed to set primary", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to set primary image")
		return
	}

	img.IsPrimary = true
	handlers.RespondData(w, http.StatusOK, imageResponse(img))
}

// Delete removes an image record and its local file.
func (h *ImageHandler) Delete(w http.ResponseWriter, r *http.Request) {
	itemID := handlers.RequireParam(w, r, "id")
	if itemID == "" {
		return
	}
	imageID := handlers.RequireParam(w, r, "imageId")
	if imageID == "" {
		return
	}

	img, err := h.images.GetByID(r.Context(), imageID)
	if err != nil {
		handlers.HandleServiceError(w, r, err)
		return
	}

	if img.ItemID != itemID {
		handlers.RespondAppError(w, r.Context(), domain.NewNotFound("image"))
		return
	}

	// Delete local file if it exists, plus any cached thumbnails the
	// width-resizer generated on demand (`<imageDir>/.thumbnails/<id>_wN.<ext>`).
	// Without this the resizer leaks ~1-N files per resolution that were
	// asked for and never cleaned — bounded growth in practice but real
	// disk waste on long-lived installs that delete & re-upload artwork.
	if localPath := h.readPathMapping(imageID); localPath != "" {
		_ = os.Remove(localPath)
		h.removePathMapping(imageID)
	}
	thumbPattern := filepath.Join(h.imageDir, ".thumbnails", imageID+"_w*")
	if matches, err := filepath.Glob(thumbPattern); err == nil {
		for _, m := range matches {
			if h.isUnderImageDir(m) {
				_ = os.Remove(m)
			}
		}
	}

	if err := h.images.DeleteByID(r.Context(), imageID); err != nil {
		h.logger.Error("failed to delete image", "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to delete image")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// RefreshLibraryImages delegates to the library.ImageRefresher service; the
// loop that used to live here (provider fetch, best-by-kind selection,
// download, save, persist) is now a single service call so this handler
// stays focused on HTTP-shaped concerns.
func (h *ImageHandler) RefreshLibraryImages(w http.ResponseWriter, r *http.Request) {
	libraryID := handlers.RequireParam(w, r, "id")
	if libraryID == "" {
		return
	}

	_ = handlers.DisableWriteDeadline(w) // una biblioteca grande pasa de 30 s
	updated, err := h.refresher.RefreshForLibrary(r.Context(), libraryID)
	if err != nil {
		h.logger.Error("image refresh failed", "library_id", libraryID, "error", err)
		handlers.RespondError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to refresh images")
		return
	}

	handlers.RespondData(w, http.StatusOK, map[string]any{"updated": updated})
}
