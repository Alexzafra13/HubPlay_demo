package federation

// Invite links — the one thing an admin shares to pair two servers.
//
//	https://pedro.example.com/join#hp1.<CODE>.<KEYHASH>
//
// The link carries everything the accepting side needs, so a
// non-technical admin pastes ONE thing instead of a URL, a code and a
// manual fingerprint comparison:
//
//   - base URL  — where the inviting server answers (before /join).
//   - CODE      — the single-use invite code body (base32, 80 bits).
//   - KEYHASH   — base64url(SHA-256(inviter's Ed25519 public key)),
//     the full 256-bit hash, not the 64-bit display fingerprint.
//
// Security model (Syncthing / Tailscale / WireGuard style): the link
// travels over a channel the two people already trust (their chat).
// The accepting server refuses to pair unless the server answering at
// the base URL holds the key whose hash is in the link — checked
// before anything is sent AND again on the key returned by the
// handshake itself. A network attacker who swaps the server can't
// produce a key matching the hash, so the old "read the fingerprint
// to each other" step is done by software, every time, instead of
// being skipped by tired humans.
//
// The fragment (#...) is never sent to a web server, so clicking the
// link in a browser doesn't leak the code into anybody's access logs.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"hubplay/internal/domain"
)

const (
	inviteLinkPath   = "/join"
	inviteLinkPrefix = "hp1."
)

// InviteLink is the decoded content of a pasted invite link.
type InviteLink struct {
	BaseURL string
	Code    string // canonical "hp-invite-XXXX" form
	KeyHash []byte // SHA-256 of the inviter's public key
}

// PublicKeyHash is the full SHA-256 of an Ed25519 public key.
func PublicKeyHash(pub ed25519.PublicKey) []byte {
	sum := sha256.Sum256(pub)
	return sum[:]
}

// BuildInviteLink renders the shareable link for an invite code.
func BuildInviteLink(baseURL, code string, pub ed25519.PublicKey) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	body := strings.ToUpper(strings.TrimPrefix(CanonicalCode(code), invitePrefix))
	hash := base64.RawURLEncoding.EncodeToString(PublicKeyHash(pub))
	return base + inviteLinkPath + "#" + inviteLinkPrefix + body + "." + hash
}

// ParseInviteLink decodes a pasted invite link. It is lenient about
// what people paste (surrounding spaces, a sentence around the link,
// a trailing slash before #) and strict about the content.
func ParseInviteLink(raw string) (*InviteLink, error) {
	s := strings.TrimSpace(raw)
	// Chat apps sometimes paste "Únete: https://...". Keep from the
	// first scheme onwards and stop at the first whitespace after it.
	if i := strings.Index(s, "http://"); i >= 0 {
		s = s[i:]
	} else if i := strings.Index(s, "https://"); i >= 0 {
		s = s[i:]
	}
	if i := strings.IndexAny(s, " \t\r\n"); i >= 0 {
		s = s[:i]
	}

	hashPos := strings.Index(s, "#")
	if hashPos < 0 {
		return nil, fmt.Errorf("%w: missing #fragment", domain.ErrInviteInvalidFormat)
	}
	before, frag := s[:hashPos], s[hashPos+1:]
	if !strings.HasPrefix(frag, inviteLinkPrefix) {
		return nil, fmt.Errorf("%w: unknown link version", domain.ErrInviteInvalidFormat)
	}
	parts := strings.Split(strings.TrimPrefix(frag, inviteLinkPrefix), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("%w: malformed fragment", domain.ErrInviteInvalidFormat)
	}

	base := strings.TrimRight(before, "/")
	if !strings.HasSuffix(base, inviteLinkPath) {
		return nil, fmt.Errorf("%w: not a /join link", domain.ErrInviteInvalidFormat)
	}
	base = strings.TrimSuffix(base, inviteLinkPath)
	if base == "" {
		return nil, fmt.Errorf("%w: missing server address", domain.ErrInviteInvalidFormat)
	}

	code := CanonicalCode(invitePrefix + parts[0])
	if err := ValidateCodeFormat(code); err != nil {
		return nil, err
	}
	hash, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(hash) != sha256.Size {
		return nil, fmt.Errorf("%w: bad key hash", domain.ErrInviteInvalidFormat)
	}
	return &InviteLink{BaseURL: base, Code: code, KeyHash: hash}, nil
}

// MatchesKey reports whether pub is the key the link was issued for.
// Constant-time: the hash isn't secret, but there's no reason to leak
// how many bytes matched.
func (l *InviteLink) MatchesKey(pub ed25519.PublicKey) bool {
	if len(pub) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(PublicKeyHash(pub), l.KeyHash) == 1
}
