package iptv

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// iptvOrgLogosURL: los logos ya no van en channels.json, tienen su propio
// fichero (https://github.com/iptv-org/api#logos).
const iptvOrgLogosURL = "https://iptv-org.github.io/api/logos.json"

// iptvOrgMaxAge: la base cambia despacio; pasado este tiempo se vuelve a
// bajar la siguiente vez que alguien pulse el botón.
const iptvOrgMaxAge = 7 * 24 * time.Hour

type iptvOrgLogo struct {
	Channel string `json:"channel"`
	Feed    string `json:"feed"` // vacío: vale para todas las señales
	InUse   bool   `json:"in_use"`
	Format  string `json:"format"`
	URL     string `json:"url"`
}

// score ordena los logos de un mismo canal: primero el que usa hoy, luego
// el general antes que el de una señal regional, y una imagen normal antes
// que un SVG (la app de TV no los pinta).
func (l iptvOrgLogo) score() int {
	n := 0
	if l.InUse {
		n += 4
	}
	if l.Feed == "" {
		n += 2
	}
	if l.Format != "SVG" {
		n++
	}
	return n
}

// IPTVOrgLogoLookup busca logos por tvg-id en la base pública de iptv-org.
// Guarda en disco lo descargado.
type IPTVOrgLogoLookup struct {
	cachePath string
	url       string
	client    *http.Client
}

func NewIPTVOrgLogoLookup(cachePath string) *IPTVOrgLogoLookup {
	return &IPTVOrgLogoLookup{
		cachePath: cachePath,
		url:       iptvOrgLogosURL,
		client:    &http.Client{Timeout: 60 * time.Second},
	}
}

// download reemplaza la copia local, con tmp + rename: una descarga a
// medias no deja un JSON roto.
func (l *IPTVOrgLogoLookup) download(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.url, nil)
	if err != nil {
		return err
	}
	resp, err := l.client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch iptv-org logos: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("iptv-org logos: HTTP %d", resp.StatusCode)
	}
	dir := filepath.Dir(l.cachePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	out, err := os.CreateTemp(dir, filepath.Base(l.cachePath)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name()) //nolint:errcheck
	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(out.Name(), l.cachePath)
}

// Load devuelve tvg-id en minúsculas → URL del logo, bajando la base si no
// está o es vieja. Con una copia vieja y la descarga fallando, sirve la copia.
func (l *IPTVOrgLogoLookup) Load(ctx context.Context) (map[string]string, error) {
	info, statErr := os.Stat(l.cachePath)
	if statErr != nil || time.Since(info.ModTime()) > iptvOrgMaxAge {
		if err := l.download(ctx); err != nil && statErr != nil {
			return nil, err
		}
	}
	data, err := os.ReadFile(l.cachePath)
	if err != nil {
		return nil, err
	}
	var logos []iptvOrgLogo
	if err := json.Unmarshal(data, &logos); err != nil {
		return nil, fmt.Errorf("parse iptv-org logos: %w", err)
	}
	out := make(map[string]string, len(logos))
	best := make(map[string]int, len(logos))
	for _, logo := range logos {
		if logo.Channel == "" || logo.URL == "" {
			continue
		}
		key := strings.ToLower(logo.Channel)
		if score := logo.score() + 1; score > best[key] {
			best[key], out[key] = score, logo.URL
		}
	}
	return out, nil
}

// iptvOrgKey deja el tvg-id como lo escribe la base: las listas de iptv-org
// le añaden la señal ("La1.es@SD").
func iptvOrgKey(tvgID string) string {
	id, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(tvgID)), "@")
	return id
}
