package web

import (
	"net/url"
	"strings"
	"testing"

	"billbird/internal/buildinfo"
)

// Die Programmversion steht auf der Kontoseite – nur nach Anmeldung, nicht auf der Anmeldeseite (verrät sonst
// Angreifern, welche Version läuft).
func TestVersionShown(t *testing.T) {
	defer func(v string) { buildinfo.Version = v }(buildinfo.Version)
	buildinfo.Version = "0.1.0"
	st, c := setup(t)
	if _, body := c.get("/login"); strings.Contains(body, "0.1.0") || strings.Contains(body, "Billbird-Version") {
		t.Error("Version auf der Anmeldeseite")
	}
	login(t, c)
	if _, body := c.get("/account"); !strings.Contains(body, "Billbird-Version 0.1.0") {
		t.Error("Version fehlt auf der Kontoseite")
	}
	reader := readerClient(t, st, c)
	if _, body := reader.get("/account"); !strings.Contains(body, "Billbird-Version 0.1.0") {
		t.Error("Version fehlt auf der Kontoseite für Leser")
	}
}

// Die Vorschau der Verfahrensdokumentation enthält die laufende Version und die beim Start vermerkten Versionen.
func TestProcdocVersions(t *testing.T) {
	defer func(v string) { buildinfo.Version = v }(buildinfo.Version)
	buildinfo.Version = "0.2.0"
	st, c := setup(t)
	login(t, c)
	for _, v := range []string{"0.1.0", "0.2.0"} {
		if err := st.RecordVersion(v); err != nil {
			t.Fatal(err)
		}
	}
	_, body, _ := c.post("/settings/verfahrensdoku", url.Values{"action": {"preview"}, "valid_from": {"2026-12-09"}})
	for _, want := range []string{"Billbird 0.2.0", "Version 0.1.0 seit", "Version 0.2.0 seit"} {
		if !strings.Contains(body, want) {
			t.Errorf("fehlt in der Vorschau: %q", want)
		}
	}
}
