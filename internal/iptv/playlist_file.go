package iptv

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"

	"hubplay/internal/domain"
	librarymodel "hubplay/internal/library/model"
)

// SavePlaylistFile guarda la lista M3U subida y devuelve cuántos canales
// trae. Se comprueba antes de guardar: importar una lista vacía borraría
// los canales que hay.
func (s *Service) SavePlaylistFile(ctx context.Context, libraryID string, r io.Reader) (int, error) {
	lib, err := s.libraries.GetByID(ctx, libraryID)
	if err != nil {
		return 0, err
	}
	if lib.SourceType != librarymodel.SourceM3UFile {
		return 0, domain.NewConflict("the library does not use an M3U file")
	}

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	channels := 0
	_, _, err = ParseM3UStream(io.TeeReader(r, zw), func(ch M3UChannel) error {
		if ch.playable() && !IsVODChannel(ch) {
			channels++
		}
		return nil
	})
	if err != nil && !errors.Is(err, ErrNotM3U) {
		return 0, fmt.Errorf("read M3U file: %w", err)
	}
	if err != nil || channels == 0 {
		return 0, domain.NewValidationError(map[string]string{"file": "is not an M3U playlist with channels"})
	}
	if err := zw.Close(); err != nil {
		return 0, fmt.Errorf("compress M3U file: %w", err)
	}
	if err := s.libraries.SavePlaylist(ctx, libraryID, gz.Bytes()); err != nil {
		return 0, err
	}
	s.logger.Info("M3U file saved", "library", libraryID, "channels", channels, "bytes_gzip", gz.Len())
	return channels, nil
}

// openPlaylist abre la lista M3U de la biblioteca: la subida o la de su URL.
func (s *Service) openPlaylist(ctx context.Context, lib *librarymodel.Library) (io.ReadCloser, error) {
	if lib.SourceType != librarymodel.SourceM3UFile {
		return s.fetchURL(ctx, playlistURL(lib), lib.TLSInsecure)
	}
	gz, err := s.libraries.Playlist(ctx, lib.ID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, errors.New("falta el archivo M3U: súbelo desde Editar")
	}
	if err != nil {
		return nil, err
	}
	return gzip.NewReader(bytes.NewReader(gz))
}
