package media

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"

	"hubplay/internal/imaging"
	librarymodel "hubplay/internal/library/model"
)

// isUnderImageDir delega en isPathUnderImageDir (ADR-021): el guard
// real resuelve symlinks antes de comparar contra imageDir, evitando
// que un symlink dentro de imageDir apuntando fuera burle la
// validación textual.
func (h *ImageHandler) isUnderImageDir(p string) bool {
	return isPathUnderImageDir(h.imageDir, p)
}

// ── Helpers ──

func (h *ImageHandler) saveImageFile(itemID, filename string, data []byte) (string, error) {
	dir := filepath.Join(h.imageDir, itemID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create dir: %w", err)
	}

	fullPath := filepath.Join(dir, filename)
	// Atomic write — if the request is interrupted mid-flight (server
	// crash, disk-full), the destination is either absent or fully
	// written. Without this, an aborted upload could leave a truncated
	// JPEG that ServeFile would happily hand back to the next caller.
	if err := imaging.AtomicWriteFile(fullPath, data, 0o644); err != nil {
		return "", fmt.Errorf("write file: %w", err)
	}

	return fullPath, nil
}

// persistManualImage is the shared tail of `Select` and `Upload`: once
// the bytes have been validated (size + content-type + dimensions),
// both flows do the exact same nine steps to put the image on disk
// and into the DB. This helper owns those steps so the two callers
// can't drift.
//
// Steps:
//  1. Compose the on-disk filename from {kind}_{8-byte sha256}{ext}.
//  2. Atomic write to {imageDir}/{itemID}/{filename}.
//  3. Compute blurhash.
//  4. Compute dominant colour pair.
//  5. Insert the DB row with IsLocked = true (manual selection).
//  6. If insert fails, remove the file (rollback).
//  7. Promote the row to primary for its kind.
//  8. Write the pathmap entry so /images/file/<id> can serve it.
//  9. Return the populated `*librarymodel.Image` so the caller can build the
//     JSON response.
//
// The (width, height) pair is optional (0 = unknown) — Select gets it
// from the request body, Upload leaves it unset and the imaging
// pipeline (blurhash / colour extract) doesn't need it.
func (h *ImageHandler) persistManualImage(
	r *http.Request,
	itemID, kind string,
	data []byte,
	contentType, providerTag string,
	width, height int,
) (*librarymodel.Image, error) {
	ext := imaging.ExtensionForContentType(contentType)
	hash := sha256.Sum256(data)
	filename := fmt.Sprintf("%s_%s%s", kind, hex.EncodeToString(hash[:8]), ext)

	localPath, err := h.saveImageFile(itemID, filename, data)
	if err != nil {
		return nil, fmt.Errorf("save file: %w", err)
	}

	bhash := imaging.ComputeBlurhash(data, h.logger)
	vibrant, muted := imaging.ExtractDominantColors(data, h.logger)

	imgID := uuid.NewString()
	img := &librarymodel.Image{
		ID:        imgID,
		ItemID:    itemID,
		Type:      kind,
		Path:      "/api/v1/images/file/" + imgID,
		Width:     width,
		Height:    height,
		Blurhash:  bhash,
		Provider:  providerTag,
		IsPrimary: false,
		// Manual pick (Select from candidates / Upload from disk):
		// the admin's choice is authoritative, so future refreshes
		// must skip this kind until the admin explicitly unlocks.
		// Plex/Jellyfin both auto-lock on any manual selection for
		// the same reason.
		IsLocked:           true,
		AddedAt:            time.Now(),
		DominantColor:      vibrant,
		DominantColorMuted: muted,
	}

	if err := h.images.Create(r.Context(), img); err != nil {
		// Rollback the on-disk artefact so we don't leave an orphan
		// file the admin can't see in the UI.
		_ = os.Remove(localPath)
		return nil, fmt.Errorf("create image record: %w", err)
	}

	if err := h.images.SetPrimary(r.Context(), itemID, kind, imgID); err != nil {
		// SetPrimary failure is logged but not fatal: the row exists
		// and the admin can re-promote manually. Returning an error
		// here would force a rollback of an already-valid DB record.
		h.logger.Error("failed to set primary", "image_id", imgID, "error", err)
	} else {
		img.IsPrimary = true
	}

	h.writePathMapping(imgID, localPath)
	return img, nil
}

// writePathMapping logs at WARN on failure — the DB record is authoritative,
// so a missing mapping only costs a fallback DB lookup on serve.
func (h *ImageHandler) writePathMapping(imageID, localPath string) {
	if err := h.pathmap.Write(imageID, localPath); err != nil {
		h.logger.Warn("pathmap write failed", "image_id", imageID, "error", err)
	}
}

// readPathMapping returns the mapped path or "" when the mapping is missing
// / invalid / unreadable. Callers fall back to the DB record in that case.
func (h *ImageHandler) readPathMapping(imageID string) string {
	p, err := h.pathmap.Read(imageID)
	if err != nil {
		return ""
	}
	return p
}

func (h *ImageHandler) removePathMapping(imageID string) {
	if err := h.pathmap.Remove(imageID); err != nil {
		h.logger.Warn("pathmap remove failed", "image_id", imageID, "error", err)
	}
}
