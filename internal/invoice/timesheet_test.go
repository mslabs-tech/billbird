package invoice

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"billbird/internal/store"
)

func sampleTimesheet() (*store.Timesheet, store.Settings) {
	inv, s := sample()
	inv.FinalizedAt = "2026-12-07T10:00:00Z"
	ts := &store.Timesheet{Invoice: inv, ProjectName: "Wetterstation", IncrementMinutes: 15,
		Entries: []store.TimeEntry{
			{Date: "2026-11-03", Minutes: 50, TaskTitle: "Montage", Note: "Mast aufgestellt"},
			{Date: "2026-11-04", Minutes: 20, Note: "Abstimmung"},
			{Date: "2026-11-20", Minutes: 90},
		}, Minutes: 160, BilledMinutes: 180}
	return ts, s
}

func TestTimesheetText(t *testing.T) {
	ts, s := sampleTimesheet()
	var b strings.Builder
	if _, err := renderTimesheet(ts, s, false, func(x string) { b.WriteString(x + "\n") }); err != nil {
		t.Fatal(err)
	}
	text := b.String()
	mustContain(t, "Stundennachweis", text,
		"Stundennachweis zur Rechnung RE-2026-0042", "Projekt: Wetterstation", "15-Minuten-Takt",
		"03.11.2026", "Montage: Mast aufgestellt", "Abstimmung", "0:50", "1:00", "0:20", "0:30", "1:30",
		"Zeitraum", "03.11.2026 – 20.11.2026",
		"Erfasst (3 Einträge)", "2:40 (2,667) Std.", "3:00 (3) Std.", "maßgeblich für die Beträge ist die Rechnung",
		"Steuernr. 123/456/78901")
	// Entwurf: ohne Nummer
	ts.Invoice.Number = ""
	b.Reset()
	renderTimesheet(ts, s, true, func(x string) { b.WriteString(x + "\n") })
	mustContain(t, "Entwurf", b.String(), "Stundennachweis zur Rechnung (Entwurf)")
}

func TestTimesheetPDFA(t *testing.T) {
	ts, s := sampleTimesheet()
	// viele Einträge: Seitenumbruch mit Kopfzeile
	for i := 0; i < 60; i++ {
		ts.Entries = append(ts.Entries, store.TimeEntry{Date: "2026-11-21", Minutes: 15, Note: strings.Repeat("lange Beschreibung ", 6)})
	}
	pdf, err := RenderTimesheet(ts, s, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Contains(pdf, []byte("pdfaid:part")) {
		t.Error("kein PDF/A")
	}
	if dir := os.Getenv("ERP_SAMPLE_DIR"); dir != "" {
		os.WriteFile(filepath.Join(dir, "stundennachweis.pdf"), pdf, 0o644)
	}
}
