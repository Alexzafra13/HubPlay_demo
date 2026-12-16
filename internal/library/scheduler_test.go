package library

import (
	"testing"
	"time"
)

// El programador miraba solo la última EDICIÓN de la biblioteca: pasadas
// 6 h desde ella, cada pasada (15 min) la veía vencida y la escaneaba otra
// vez. Cuenta también el último escaneo.
func TestScanDue_CuentaElUltimoEscaneo(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	editada := now.Add(-48 * time.Hour)
	cases := []struct {
		name   string
		ultimo time.Time
		want   bool
	}{
		{"escaneada hace 15 min", now.Add(-15 * time.Minute), false},
		{"escaneada hace 7 h", now.Add(-7 * time.Hour), true},
		{"nunca escaneada desde el arranque", time.Time{}, true},
	}
	for _, c := range cases {
		if got := scanDue(now, editada, c.ultimo, 6*time.Hour); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	// Recién editada (o creada): espera al intervalo desde la edición.
	if scanDue(now, now.Add(-time.Hour), time.Time{}, 6*time.Hour) {
		t.Error("editada hace 1 h no toca")
	}
}
