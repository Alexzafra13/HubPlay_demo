package provider

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("dial tcp: connection refused")
}

// Un fallo de red no debe sacar la API key (va en la URL) en el error, que
// acaba en los logs.
func TestProviders_NetworkErrorDoesNotLeakAPIKey(t *testing.T) {
	const key = "super-secret-key"
	client := &http.Client{Transport: failingTransport{}}

	tm := &TMDbProvider{apiKey: key, client: client, lang: "en-US"}
	var out map[string]any
	err := tm.get(context.Background(), "/movie/1", map[string][]string{}, &out)
	if err == nil || strings.Contains(err.Error(), key) {
		t.Errorf("tmdb error = %v; must fail without the key", err)
	}

	fa := &FanartProvider{apiKey: key, client: client}
	err = fa.get(context.Background(), "/movies/1", &out)
	if err == nil || strings.Contains(err.Error(), key) {
		t.Errorf("fanart error = %v; must fail without the key", err)
	}
}
