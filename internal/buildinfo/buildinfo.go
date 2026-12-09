// Package buildinfo kennt die Programmversion. Sie wird beim Bauen eines Releases gesetzt:
//
//	go build -ldflags "-X billbird/internal/buildinfo.Version=0.1.0" ./cmd/billbird
//
// Ohne diese Angabe (Entwicklung, selbst gebaut) heißt die Version "dev".
package buildinfo

import (
	"regexp"
	"runtime/debug"
)

// Version ist die Release-Version ohne führendes „v“ (z. B. "0.1.0") oder "dev".
var Version = "dev"

var semver = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$`)

// Released meldet, ob das Programm als Release mit gültiger Versionsnummer gebaut wurde.
func Released() bool { return semver.MatchString(Version) }

// String liefert die Version zum Anzeigen: die Release-Version oder "dev", bei Entwicklungsständen
// mit dem Commit, falls Go ihn beim Bauen eingetragen hat (z. B. "dev (1a2b3c4)").
func String() string {
	if Released() {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		rev, dirty := "", false
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
		if len(rev) > 7 {
			rev = rev[:7]
		}
		if rev != "" {
			if dirty {
				rev += ", geändert"
			}
			return "dev (" + rev + ")"
		}
	}
	return "dev"
}
