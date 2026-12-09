package upload

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanSubpath_AcceptsValid(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{".", ""},
		{"/", ""},
		{"   ", ""},
		{"Movies", "Movies"},
		{"Movies/Action", "Movies/Action"},
		// Backslash → slash normalization (clients en Windows).
		{`Movies\Drama`, "Movies/Drama"},
		// Doble slash colapsa.
		{"Movies//Action", "Movies/Action"},
		// Trailing slash queda fuera del canónico.
		{"Movies/Action/", "Movies/Action"},
		{"/Movies/Drama/", ""}, // Wait — leading slash es ABS, rechazo
	}
	for _, tc := range cases {
		got, err := CleanSubpath(tc.in)
		// El caso "/Movies/Drama/" debe fallar por leading slash; lo
		// trato aparte abajo.
		if strings.HasPrefix(tc.in, "/") && tc.in != "/" {
			if err == nil {
				t.Errorf("Sanitize(%q) accepted absolute path", tc.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("Sanitize(%q) err: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCleanSubpath_RejectsTraversal(t *testing.T) {
	cases := []string{
		"..",
		"../etc",
		"Movies/../etc",
		"Movies/../../../etc/passwd",
		`Movies\..\..\etc`,
	}
	for _, in := range cases {
		_, err := CleanSubpath(in)
		if !errors.Is(err, ErrSubpathInvalid) {
			t.Errorf("Sanitize(%q) = %v, want ErrSubpathInvalid", in, err)
		}
	}
}

func TestCleanSubpath_RejectsAbsoluteAndDrive(t *testing.T) {
	cases := []string{
		"/etc/passwd",
		"/var/lib/hubplay",
		`C:\Windows`,
		`D:\Movies`,
	}
	for _, in := range cases {
		_, err := CleanSubpath(in)
		if !errors.Is(err, ErrSubpathInvalid) {
			t.Errorf("Sanitize(%q) accepted absolute, err = %v", in, err)
		}
	}
}

// Las carpetas existentes se nombran tal cual: sanear "Ocean's Eleven"
// apuntaba a "Ocean_s Eleven", que no existe.
func TestCleanSubpath_KeepsNamesVerbatim(t *testing.T) {
	got, err := CleanSubpath("Películas/Ocean's Eleven (2001)/Extras, 1080p!")
	if err != nil || got != "Películas/Ocean's Eleven (2001)/Extras, 1080p!" {
		t.Errorf("got %q err %v", got, err)
	}
	if _, err := CleanSubpath("Movies/a\x00b"); !errors.Is(err, ErrSubpathInvalid) {
		t.Errorf("control char accepted: %v", err)
	}
}

func TestNewEntryPath_SanitizesOnlyTheNewName(t *testing.T) {
	got, err := NewEntryPath("Ocean's Eleven (2001)/Nueva: carpeta?")
	if err != nil || got != "Ocean's Eleven (2001)/Nueva_ carpeta" {
		t.Errorf("got %q err %v", got, err)
	}
	if _, err := NewEntryPath("Movies/..."); !errors.Is(err, ErrSubpathInvalid) {
		t.Errorf("name empty after sanitising accepted: %v", err)
	}
}

func TestResolveSubpath_HappyPath(t *testing.T) {
	root := t.TempDir()
	full, err := ResolveSubpath(root, "Movies/Drama")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	want := filepath.Join(root, "Movies", "Drama")
	if full != want {
		t.Errorf("got %s, want %s", full, want)
	}
}

func TestResolveSubpath_RootIsLibraryRoot(t *testing.T) {
	root := t.TempDir()
	full, err := ResolveSubpath(root, "")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if full != root {
		t.Errorf("got %s, want %s", full, root)
	}
}

func TestResolveSubpath_RejectsTraversal(t *testing.T) {
	root := t.TempDir()
	_, err := ResolveSubpath(root, "Movies/../../escape")
	if err == nil {
		t.Error("traversal accepted")
	}
}
