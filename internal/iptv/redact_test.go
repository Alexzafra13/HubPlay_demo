package iptv

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRedactURL(t *testing.T) {
	cases := map[string]string{
		"http://prov.example:8080/get.php?username=u1&password=p1&type=m3u": "http://prov.example:8080/get.php",
		"http://prov.example/live/u1/p1/123.ts":                             "http://prov.example/…/123.ts",
		"https://user:pass@epg.example/guide.xml.gz":                        "https://epg.example/guide.xml.gz",
		"https://cdn.example/":                                              "https://cdn.example",
		"not a url":                                                         "[url]",
	}
	for in, want := range cases {
		if got := redactURL(in); got != want {
			t.Errorf("redactURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// Un fallo de red al descargar la lista no saca usuario/clave del
// proveedor en el error (acaba en logs).
func TestFetchURL_ErrorHasNoCredentials(t *testing.T) {
	s := &Service{httpClient: newTestFailingClient()}
	_, err := s.fetchURL(context.Background(), "http://prov.example/get.php?username=u1&password=s3cr3t", false)
	if err == nil || strings.Contains(err.Error(), "s3cr3t") || strings.Contains(err.Error(), "u1") {
		t.Fatalf("error = %v; no debe llevar credenciales", err)
	}
	if !errors.Is(err, errDialRefused) {
		t.Errorf("la causa debe seguir envuelta: %v", err)
	}
}

var errDialRefused = errors.New("dial tcp: connection refused")

type refusingTransport struct{}

func (refusingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, errDialRefused }

func newTestFailingClient() *http.Client { return &http.Client{Transport: refusingTransport{}} }

// Hay servidores que mandan "guia.xml.gz" ya descomprimido: fallaba con
// "gzip: invalid header" y no había guía.
func TestMaybeDecompress_MiraElContenidoNoElNombre(t *testing.T) {
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte("<tv/>"))
	_ = zw.Close()
	for name, body := range map[string][]byte{"plano": []byte("<tv/>"), "comprimido": gz.Bytes()} {
		r, err := maybeDecompress(io.NopCloser(bytes.NewReader(body)), "http://x/guia.xml.gz")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got, _ := io.ReadAll(r); string(got) != "<tv/>" {
			t.Errorf("%s: %q", name, got)
		}
	}
}
