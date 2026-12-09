package stream

import (
	"context"
	"sync"

	"hubplay/internal/event"
	librarymodel "hubplay/internal/library/model"
)

// Indexación de keyframes tras cada escaneo: así el primer play de un
// fichero que va por remux ya usa segmentos exactos en vez del remux
// continuo (que salta peor).

// StartKeyframeIndexer indexa la biblioteca que acaba de escanearse.
// Devuelve la función que corta el recorrido en curso y espera a que
// salga; llamarla al apagar.
func (m *Manager) StartKeyframeIndexer(parent context.Context) (stop func()) {
	if m.bus == nil || m.keyframes == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	// Una biblioteca cada vez: indexar es leer ficheros enteros.
	var mu sync.Mutex
	unsub := m.bus.Subscribe(event.LibraryScanCompleted, func(e event.Event) {
		libID, _ := e.Data["library_id"].(string)
		if libID == "" {
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			mu.Lock()
			defer mu.Unlock()
			if err := m.IndexLibraryKeyframes(ctx, libID); err != nil && ctx.Err() == nil {
				m.logger.Warn("keyframe indexing of library failed", "library_id", libID, "error", err)
			}
		}()
	})
	return func() {
		unsub()
		cancel()
		wg.Wait()
	}
}

// IndexLibraryKeyframes indexa, de uno en uno, los vídeos de la
// biblioteca que se servirían por remux a la web o a un amigo (la
// federación siempre pide HLS). Los ya indexados se saltan sin leerlos.
func (m *Manager) IndexLibraryKeyframes(ctx context.Context, libraryID string) error {
	indexed := 0
	for _, kind := range []string{"movie", "episode"} {
		items, err := m.items.ListAll(ctx, librarymodel.ItemFilter{LibraryID: libraryID, Type: kind})
		if err != nil {
			return err
		}
		for _, item := range items {
			if !item.IsAvailable || item.Path == "" {
				continue
			}
			streams, err := m.streams.ListByItem(ctx, item.ID)
			if err != nil {
				return err
			}
			d := RequireHLS(Decide(item, streams, nil, "", -1), item, streams, nil, "", -1)
			if d.Method != MethodDirectStream {
				continue
			}
			if err := m.keyframes.Index(ctx, item.Path); err != nil {
				return err
			}
			indexed++
		}
	}
	m.logger.Info("keyframe indexing of library done", "library_id", libraryID, "remuxable", indexed)
	return nil
}
