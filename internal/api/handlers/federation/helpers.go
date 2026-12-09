package fedhandler

import (
	"net/http"
	"regexp"
)

// imageServer is the local interface the federation image handler
// needs from the media.ImageHandler. Only the methods actually called
// are listed, keeping the dependency narrow.
type imageServer interface {
	ServeImageByID(w http.ResponseWriter, r *http.Request, imageID string)
}

// validSegmentName matches only safe HLS segment filenames
// (e.g. segment00001.ts, stream.m3u8).
var validSegmentName = regexp.MustCompile(`^(segment\d{5}\.ts|stream\.m3u8)$`)

// remuxSegmentIndex extrae el índice de "segment00042.ts" (remux por
// segmentos).
var remuxSegmentIndex = regexp.MustCompile(`^segment(\d+)\.ts$`)
