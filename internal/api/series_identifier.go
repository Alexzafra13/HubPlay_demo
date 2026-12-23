package api

import (
	"context"

	librarymodel "hubplay/internal/library/model"
	"hubplay/internal/scanner"
)

// seriesIdentifier: al identificar una serie, sus temporadas y episodios
// siguen siendo los de la anterior hasta que un escaneo los pide con el id
// nuevo. Se lanza ya en vez de esperar al programado (6 h).
type seriesIdentifier struct {
	*scanner.Scanner
	libraries interface {
		GetItem(ctx context.Context, id string) (*librarymodel.Item, error)
		RequestScan(ctx context.Context, libraryID string) error
	}
}

func (s seriesIdentifier) IdentifyAndApply(ctx context.Context, itemID, externalID string) error {
	if err := s.Scanner.IdentifyAndApply(ctx, itemID, externalID); err != nil {
		return err
	}
	item, err := s.libraries.GetItem(ctx, itemID)
	if err != nil || item.Type != "series" {
		return err
	}
	return s.libraries.RequestScan(ctx, item.LibraryID)
}
