package handlers

import "testing"

func TestValidSegmentName(t *testing.T) {
	accept := []string{"segment00000.ts", "segment12345.ts", "segment99999.ts", "stream.m3u8"}
	reject := []string{
		"", "evil.sh", "../etc/passwd", "segment.ts", "segment1.ts",
		"segment000001.ts", "SEGMENT00001.ts", "stream.m3u", "foo/segment00001.ts",
		"segment00001.ts.sh",
	}
	for _, name := range accept {
		if !ValidSegmentName(name) {
			t.Errorf("accept %q: should match but didn't", name)
		}
	}
	for _, name := range reject {
		if ValidSegmentName(name) {
			t.Errorf("reject %q: matched but shouldn't", name)
		}
	}
}
