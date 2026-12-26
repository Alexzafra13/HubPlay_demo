package handlers

import (
	"net/http"
	"time"
)

// DisableWriteDeadline quita el WriteTimeout del servidor (30 s, pensado para
// JSON) a una respuesta larga: vídeo, SSE, una copia de la base de datos. Hay
// que llamarla antes de escribir. Si el ResponseWriter no lo admite devuelve
// error y se queda el tope de siempre: se puede ignorar.
func DisableWriteDeadline(w http.ResponseWriter) error {
	return http.NewResponseController(w).SetWriteDeadline(time.Time{})
}

// AllowSlowUpload es lo mismo para una petición con un fichero grande dentro:
// sin ella, a los 15 s (ReadTimeout) se corta a medio subir. Antes de leer el
// cuerpo.
func AllowSlowUpload(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	_ = DisableWriteDeadline(w)
}
