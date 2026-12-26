package iptv

import (
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"
)

// ErrNotXMLTV signals that the body the parser was handed is not an
// XMLTV document — typically an HTML error page from the EPG provider
// (account suspended, IP blocked by court order in ES, captive portal,
// rate-limit, etc.). The service layer maps it to a friendly admin-
// facing message instead of a generic XML decode error.
var ErrNotXMLTV = errors.New("response is not an XMLTV document (got HTML/other)")

// EPGChannel represents a channel definition from XMLTV.
//
// XMLTV files typically list multiple `<display-name>` entries per
// channel — e.g. "La 1", "La 1 HD", "La 1.TV" — so a single playlist
// can match against any of the aliases. We keep them all; the matcher
// in service.go tries each variant before giving up.
type EPGChannel struct {
	ID           string
	Name         string   // first display-name (kept for backwards-compat)
	DisplayNames []string // all display-names, in source order
	Icon         string
}

// EPGProgram represents a program entry from XMLTV.
type EPGProgram struct {
	ChannelID   string
	Title       string
	Description string
	Category    string
	IconURL     string
	Start       time.Time
	Stop        time.Time
}

// EPGStreamHandler receives parsed elements from ParseXMLTVStream as
// the decoder sees them. Channel definitions arrive first (assuming
// the conventional XMLTV ordering); programmes follow. Returning a
// non-nil error from either method aborts the parse with that error
// surfaced.
//
// The same EPGProgram value MUST NOT be retained beyond the call —
// the parser may reuse internal buffers between invocations. Copy
// any field you need to keep.
type EPGStreamHandler interface {
	OnChannel(EPGChannel) error
	OnProgramme(EPGProgram) error
}

// xmlTVChannel / xmlTVProgramme / xmlTVText / xmlTVIcon describe the
// individual elements DecodeElement parses one-at-a-time. There is
// intentionally no `xmlTV` root struct — that would invite eager
// decoding of the whole document.

type xmlTVChannel struct {
	ID          string      `xml:"id,attr"`
	DisplayName []xmlTVText `xml:"display-name"`
	Icon        []xmlTVIcon `xml:"icon"`
}

type xmlTVProgramme struct {
	Start    string      `xml:"start,attr"`
	Stop     string      `xml:"stop,attr"`
	Channel  string      `xml:"channel,attr"`
	Title    []xmlTVText `xml:"title"`
	Desc     []xmlTVText `xml:"desc"`
	Category []xmlTVText `xml:"category"`
	Icon     []xmlTVIcon `xml:"icon"`
}

type xmlTVText struct {
	Lang string `xml:"lang,attr"`
	Text string `xml:",chardata"`
}

type xmlTVIcon struct {
	Src string `xml:"src,attr"`
}

// ParseXMLTVStream walks the XMLTV document token-by-token. Memory
// usage is bounded by the size of one <channel> or <programme>
// element regardless of how many programmes the feed contains.
//
// Programmes with unparseable start/stop attributes are dropped with
// a warning log and reflected in the returned skippedPrograms count
// — same semantics as the eager parser.
//
// Aborts on the first hard XML error (malformed structure, mismatched
// tags). Does NOT abort on element-level decode failures — those are
// reported via the handler-style log + skip path.
func ParseXMLTVStream(r io.Reader, h EPGStreamHandler) (skippedPrograms int, err error) {
	// Sniff first non-whitespace byte. If it is "<" *not* followed by
	// "?xml" or an XML element, we are looking at HTML — almost
	// certainly an error page from the EPG provider (same failure
	// mode as the M3U side: account suspended, IP blocked, captive
	// portal, rate-limit). XMLTV documents legitimately start with
	// "<" too, so we look a bit further to distinguish "<!DOCTYPE
	// html" / "<html" from a real XML preamble.
	br := bufio.NewReaderSize(r, 4096)
	if isHTML, perr := looksLikeHTML(br); perr == nil && isHTML {
		return 0, ErrNotXMLTV
	}

	dec := xml.NewDecoder(br)
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) {
		// Accept any charset declaration. Real-world XMLTV feeds
		// occasionally claim "ISO-8859-1" but ship UTF-8; the Go
		// stdlib chokes on the unknown charset before getting to
		// the bytes, so we pass through unchanged.
		return in, nil
	}

	for {
		tok, tokErr := dec.Token()
		if tokErr == io.EOF {
			return skippedPrograms, nil
		}
		if tokErr != nil {
			return skippedPrograms, fmt.Errorf("parse XMLTV: %w", tokErr)
		}

		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}

		switch se.Name.Local {
		case "channel":
			var raw xmlTVChannel
			if dErr := dec.DecodeElement(&raw, &se); dErr != nil {
				return skippedPrograms, fmt.Errorf("decode channel: %w", dErr)
			}
			if hErr := h.OnChannel(toEPGChannel(raw)); hErr != nil {
				return skippedPrograms, hErr
			}

		case "programme":
			var raw xmlTVProgramme
			if dErr := dec.DecodeElement(&raw, &se); dErr != nil {
				return skippedPrograms, fmt.Errorf("decode programme: %w", dErr)
			}
			prog, dropReason := toEPGProgram(raw)
			if dropReason != "" {
				skippedPrograms++
				slog.Warn("skipping XMLTV programme",
					"channel", raw.Channel,
					"reason", dropReason,
					"start", raw.Start,
					"stop", raw.Stop,
				)
				continue
			}
			if hErr := h.OnProgramme(prog); hErr != nil {
				return skippedPrograms, hErr
			}
		}
	}
}

// toEPGChannel projects the XML-decoded element into the public
// shape. Skips empty display-names; the matcher already tolerates
// missing aliases.
func toEPGChannel(raw xmlTVChannel) EPGChannel {
	out := EPGChannel{ID: raw.ID}
	if len(raw.DisplayName) > 0 {
		out.Name = raw.DisplayName[0].Text
		out.DisplayNames = make([]string, 0, len(raw.DisplayName))
		for _, dn := range raw.DisplayName {
			if dn.Text != "" {
				out.DisplayNames = append(out.DisplayNames, dn.Text)
			}
		}
	}
	if len(raw.Icon) > 0 {
		out.Icon = raw.Icon[0].Src
	}
	return out
}

// toEPGProgram projects the XML-decoded programme into the public
// shape, parsing time attributes. Returns a non-empty dropReason when
// the programme should be skipped — the caller logs + counts.
func toEPGProgram(raw xmlTVProgramme) (EPGProgram, string) {
	start, err := parseXMLTVTime(raw.Start)
	if err != nil {
		return EPGProgram{}, "unparseable start time"
	}
	stop, err := parseXMLTVTime(raw.Stop)
	if err != nil {
		return EPGProgram{}, "unparseable stop time"
	}
	prog := EPGProgram{
		ChannelID: raw.Channel,
		Start:     start,
		Stop:      stop,
	}
	if len(raw.Title) > 0 {
		prog.Title = raw.Title[0].Text
	}
	if len(raw.Desc) > 0 {
		prog.Description = raw.Desc[0].Text
	}
	if len(raw.Category) > 0 {
		prog.Category = raw.Category[0].Text
	}
	if len(raw.Icon) > 0 {
		prog.IconURL = raw.Icon[0].Src
	}
	return prog, ""
}

// parseXMLTVTime parses XMLTV time format: "20060102150405 -0700" or "20060102150405".
func parseXMLTVTime(s string) (time.Time, error) {
	// Try with timezone offset
	if t, err := time.Parse("20060102150405 -0700", s); err == nil {
		return t, nil
	}
	// Try without timezone
	if t, err := time.Parse("20060102150405", s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("invalid XMLTV time: %q", s)
}

// looksLikeHTML peeks at the head of the buffered reader (without
// consuming) and returns true if the body looks like an HTML/error
// page rather than an XMLTV document. We can't just check for "<"
// because real XMLTV starts with "<?xml" or "<tv". Bytes are not
// consumed — the xml.Decoder still sees the full stream.
func looksLikeHTML(br *bufio.Reader) (bool, error) {
	const maxScan = 512
	prefix, err := br.Peek(maxScan)
	if err != nil && err != io.EOF && len(prefix) == 0 {
		return false, err
	}
	// Skip leading whitespace.
	i := 0
	for i < len(prefix) {
		switch prefix[i] {
		case ' ', '\t', '\r', '\n':
			i++
			continue
		}
		break
	}
	rest := prefix[i:]
	if len(rest) == 0 || rest[0] != '<' {
		// Not starting with '<' at all — let the xml decoder produce
		// its own error. Common case: empty body.
		return false, nil
	}
	// Lower-cased view for prefix matching.
	head := bytes_toLowerASCII(rest, 32)
	htmlSignals := []string{"<!doctype html", "<html", "<head", "<body", "<script", "<meta"}
	for _, s := range htmlSignals {
		if hasPrefix(head, s) {
			return true, nil
		}
	}
	return false, nil
}

// bytes_toLowerASCII returns the first n bytes of b lower-cased
// (ASCII-only). Avoids pulling in bytes.ToLower on a slice we don't
// need to copy in full.
func bytes_toLowerASCII(b []byte, n int) []byte {
	if n > len(b) {
		n = len(b)
	}
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		c := b[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

func hasPrefix(b []byte, p string) bool {
	if len(b) < len(p) {
		return false
	}
	for i := 0; i < len(p); i++ {
		if b[i] != p[i] {
			return false
		}
	}
	return true
}
