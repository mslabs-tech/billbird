package epc

import (
	"bytes"
	"strings"
	"testing"
)

func TestPayload(t *testing.T) {
	got, err := Payload(Transfer{Name: "Hosting AG", IBAN: "de89 3704 0044 0532 0130 00", Cents: 1190, Reference: "RE 4711"})
	want := "BCD\n002\n1\nSCT\n\nHosting AG\nDE89370400440532013000\nEUR11.90\n\n\nRE 4711"
	if err != nil || got != want {
		t.Fatalf("%v\n%q\n%q", err, got, want)
	}
	// BIC, große Beträge, Kürzen nach Zeichen (Umlaut an der Grenze bleibt ganz), Zeilenumbrüche
	name := strings.Repeat("a", 69) + "ä" + "überzählig"
	ref := "Zeile 1\nZeile 2 " + strings.Repeat("ö", 200)
	got, err = Payload(Transfer{Name: name, IBAN: "DE89370400440532013000", BIC: "cobadeffxxx", Cents: 99999999999, Reference: ref})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(got, "\n")
	if len(lines) != 11 || lines[4] != "COBADEFFXXX" || lines[5] != strings.Repeat("a", 69)+"ä" || lines[7] != "EUR999999999.99" ||
		len([]rune(lines[10])) != 140 || !strings.HasPrefix(lines[10], "Zeile 1 Zeile 2 ööö") {
		t.Errorf("Felder: %q", lines)
	}
	for name, tr := range map[string]Transfer{
		"ohne IBAN": {Name: "x", Cents: 1},
		"ohne Name": {Name: " \n ", IBAN: "DE89370400440532013000", Cents: 1},
		"0 €":       {Name: "x", IBAN: "DE89370400440532013000", Cents: 0},
		"negativ":   {Name: "x", IBAN: "DE89370400440532013000", Cents: -100},
		"zu groß":   {Name: "x", IBAN: "DE89370400440532013000", Cents: 100000000000},
	} {
		if _, err := Payload(tr); err == nil {
			t.Errorf("%s angenommen", name)
		}
	}
	png, err := PNG(Transfer{Name: "Hosting AG", IBAN: "DE89370400440532013000", Cents: 1})
	if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Errorf("PNG: %v", err)
	}
}
