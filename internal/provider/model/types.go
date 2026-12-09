package model

import "time"

// ProviderConfig es la configuración guardada de un proveedor (TMDb,
// Fanart.tv). Vive aquí para que handlers y manager no importen db.
type ProviderConfig struct {
	Name       string
	Type       string // metadata, image
	Version    string
	Status     string // active, disabled
	Priority   int
	ConfigJSON string
	APIKey     string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
