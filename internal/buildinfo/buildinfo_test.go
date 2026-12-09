package buildinfo

import (
	"strings"
	"testing"
)

func TestReleased(t *testing.T) {
	defer func(v string) { Version = v }(Version)
	for v, want := range map[string]bool{
		"0.1.0": true, "1.12.3": true, "0.2.0-rc.1": true,
		"dev": false, "": false, "v0.1.0": false, "0.1": false, "01.0.0": false, "0.1.0 ": false, "0.1.0+x": false,
	} {
		Version = v
		if Released() != want {
			t.Errorf("Released(%q) = %v", v, !want)
		}
	}
	Version = "0.1.0"
	if String() != "0.1.0" {
		t.Errorf("String() = %q", String())
	}
	Version = "dev"
	if s := String(); !strings.HasPrefix(s, "dev") {
		t.Errorf("String() = %q", s)
	}
}
