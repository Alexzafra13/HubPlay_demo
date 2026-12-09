package torrentstream

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Un error de red de Go (*url.Error) lleva la URL entera, y la de Torznab
// lleva ?apikey=: acababa en los logs y en el estado del panel.
func TestIndexerErrors_DoNotLeakAPIKey(t *testing.T) {
	const key = "s3cr3t-api-key"
	srv := httptest.NewServer(http.NotFoundHandler())
	dead := srv.URL + "/torznab"
	srv.Close() // conexión rechazada: el error es un *url.Error

	if err := pingTorznab(context.Background(), http.DefaultClient, dead, key); err == nil || strings.Contains(err.Error(), key) {
		t.Errorf("ping error leaks the key or is nil: %v", err)
	}

	var logs bytes.Buffer
	c := NewTorznabClient(StaticIndexers{{Name: "x", URL: dead, APIKey: key}},
		slog.New(slog.NewTextHandler(&logs, nil)))
	_, err := c.Search(context.Background(), Query{Type: MediaTypeMovie, Title: "Matrix"})
	if err != nil && strings.Contains(err.Error(), key) {
		t.Errorf("search error leaks the key: %v", err)
	}
	if strings.Contains(logs.String(), key) {
		t.Errorf("logs leak the key: %s", logs.String())
	}
}
