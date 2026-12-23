package fedhandler

import "net/http"

// imageServer is the local interface the federation image handler
// needs from the media.ImageHandler. Only the methods actually called
// are listed, keeping the dependency narrow.
type imageServer interface {
	ServeImageByID(w http.ResponseWriter, r *http.Request, imageID string)
}
