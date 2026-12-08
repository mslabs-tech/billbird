package pdfa

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-pdf/fpdf"
)

func source(t *testing.T) []byte {
	t.Helper()
	p := fpdf.New("P", "mm", "A4", "")
	p.SetTitle("wird ersetzt", true)
	p.AddPage()
	p.SetFont("Helvetica", "", 12)
	p.SetTextColor(200, 20, 20)
	p.Cell(40, 10, "Hallo")
	p.AddPage()
	p.Cell(40, 10, "Seite 2")
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

var when = time.Date(2026, 12, 7, 15, 4, 5, 0, time.FixedZone("CET", 3600))

const invoiceXML = `<?xml version="1.0" encoding="UTF-8"?><rsm:CrossIndustryInvoice xmlns:rsm="urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100">Müller &amp; Söhne</rsm:CrossIndustryInvoice>`

func convert(t *testing.T, m Meta) []byte {
	t.Helper()
	out, err := Convert(source(t), m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var reObj = regexp.MustCompile(`(?m)^(\d+) 0 obj\n`)

// objects liest die Objekte über die eigene Querverweistabelle und prüft dabei jeden Offset.
func objects(t *testing.T, pdf []byte) (map[int]string, string) {
	t.Helper()
	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindSubmatch(pdf)
	if m == nil {
		t.Fatal("Dateiende nicht „startxref … EOF“")
	}
	xref, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(pdf[xref:], []byte("xref\n0 ")) {
		t.Fatalf("startxref %d zeigt nicht auf die Tabelle", xref)
	}
	lines := strings.Split(string(pdf[xref:]), "\n")
	count, _ := strconv.Atoi(strings.Fields(lines[1])[1])
	if lines[2] != "0000000000 65535 f " {
		t.Errorf("Eintrag 0: %q", lines[2])
	}
	objs := map[int]string{}
	for n := 1; n < count; n++ {
		e := lines[2+n]
		if len(e)+1 != 20 || !strings.HasSuffix(e, " 00000 n ") {
			t.Fatalf("Eintrag %d hat nicht 20 Byte: %q", n, e)
		}
		off, _ := strconv.Atoi(e[:10])
		head := strconv.Itoa(n) + " 0 obj\n"
		if !bytes.HasPrefix(pdf[off:], []byte(head)) {
			t.Fatalf("Offset von Objekt %d zeigt auf %q", n, pdf[off:off+12])
		}
		end := bytes.Index(pdf[off:], []byte("endobj\n"))
		if s := bytes.Index(pdf[off:], []byte("stream\n")); s >= 0 && s < end {
			// Stream: /Length muss genau stimmen, danach EOL und endstream
			lm := regexp.MustCompile(`/Length (\d+)`).FindSubmatch(pdf[off : off+s])
			if lm == nil {
				t.Fatalf("Objekt %d: /Length fehlt", n)
			}
			l, _ := strconv.Atoi(string(lm[1]))
			start := off + s + len("stream\n")
			if !bytes.HasPrefix(pdf[start+l:], []byte("\nendstream\nendobj\n")) {
				t.Fatalf("Objekt %d: /Length %d passt nicht zum Datenstrom", n, l)
			}
			end = start + l - off + len("\nendstream\n")
		}
		objs[n] = string(pdf[off+len(head) : off+end])
	}
	trailer := string(pdf[bytes.Index(pdf, []byte("trailer\n")):])
	if !strings.Contains(trailer, "/Size "+strconv.Itoa(count)+" ") {
		t.Errorf("/Size passt nicht zu %d Einträgen: %s", count, trailer)
	}
	if got := len(reObj.FindAll(pdf, -1)); got != count-1 {
		t.Errorf("%d Objekte in der Datei, %d in der Tabelle", got, count-1)
	}
	return objs, trailer
}

func ref(t *testing.T, s, key string) int {
	t.Helper()
	m := regexp.MustCompile(regexp.QuoteMeta(key) + `\s*(\d+) 0 R`).FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("%s fehlt in %s", key, s)
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func streamData(t *testing.T, obj string) []byte {
	t.Helper()
	i := strings.Index(obj, "stream\n")
	j := strings.LastIndex(obj, "\nendstream")
	data := []byte(obj[i+len("stream\n") : j])
	if strings.Contains(obj[:i], "/FlateDecode") {
		zr, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if data, err = io.ReadAll(zr); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func TestConvertFacturX(t *testing.T) {
	out := convert(t, Meta{Title: "Rechnung RE-2026-0001", Author: "Müller & Söhne <GmbH>", Created: when, FacturX: []byte(invoiceXML), Profile: "EN 16931"})

	// Kopf: PDF 1.7 und Binärkommentar mit vier Bytes ≥ 128
	if !bytes.HasPrefix(out, []byte("%PDF-1.7\n%")) || out[10] < 128 || out[11] < 128 || out[12] < 128 || out[13] < 128 || out[14] != '\n' {
		t.Fatalf("Kopf: %q", out[:16])
	}
	for _, bad := range []string{"/Encrypt", "/JavaScript", "/JS ", "/LZWDecode", "FPDF"} {
		if bytes.Contains(out, []byte(bad)) {
			t.Errorf("enthält %s", bad)
		}
	}
	objs, trailer := objects(t, out)
	if !regexp.MustCompile(`/ID \[<([0-9a-f]{32})> <([0-9a-f]{32})>\]`).MatchString(trailer) {
		t.Errorf("Trailer ohne /ID: %s", trailer)
	}

	cat := objs[ref(t, trailer, "/Root")]
	for _, want := range []string{"/Type /Catalog", "/Pages ", "/Metadata ", "/OutputIntents [", "/AF [", "/Names << /EmbeddedFiles << /Names [(factur-x.xml) "} {
		if !strings.Contains(cat, want) {
			t.Errorf("Katalog ohne %q: %s", want, cat)
		}
	}
	if pages := objs[ref(t, cat, "/Pages")]; !strings.Contains(pages, "/Count 2") {
		t.Errorf("Seitenbaum: %s", pages)
	}

	// Ausgabeprofil
	oi := objs[ref(t, cat, "/OutputIntents [")]
	if !strings.Contains(oi, "/S /GTS_PDFA1") || !strings.Contains(oi, "/OutputConditionIdentifier (sRGB IEC61966-2.1)") {
		t.Errorf("OutputIntent: %s", oi)
	}
	iccObj := objs[ref(t, oi, "/DestOutputProfile")]
	if !strings.Contains(iccObj, "/N 3") || !bytes.Equal(streamData(t, iccObj), SRGBProfile()) {
		t.Error("ICC-Profil nicht eingebettet")
	}

	// Anhang
	spec := objs[ref(t, cat, "/AF [")]
	for _, want := range []string{"/Type /Filespec", "/F (factur-x.xml)", "/UF " + textString("factur-x.xml"), "/AFRelationship /Alternative"} {
		if !strings.Contains(spec, want) {
			t.Errorf("Filespec ohne %q: %s", want, spec)
		}
	}
	ef := regexp.MustCompile(`/EF << /F (\d+) 0 R /UF (\d+) 0 R >>`).FindStringSubmatch(spec)
	if ef == nil || ef[1] != ef[2] {
		t.Fatalf("/EF: %s", spec)
	}
	file := objs[ref(t, spec, "/EF << /F")]
	if !strings.Contains(file, "/Type /EmbeddedFile /Subtype /text#2Fxml") || !strings.Contains(file, "/ModDate (D:20261207140405+00'00')") ||
		!strings.Contains(file, "/Size "+strconv.Itoa(len(invoiceXML))) {
		t.Errorf("EmbeddedFile: %.300s", file)
	}
	if got := streamData(t, file); string(got) != invoiceXML {
		t.Errorf("XML verändert: %s", got)
	}

	// Info und XMP stimmen überein (Zeit in UTC: 15:04:05 MEZ = 14:04:05 UTC)
	info := objs[ref(t, trailer, "/Info")]
	for _, want := range []string{"/Title " + textString("Rechnung RE-2026-0001"), "/Author " + textString("Müller & Söhne <GmbH>"),
		"/Creator " + textString("Billbird"), "/Producer " + textString("Billbird"),
		"/CreationDate (D:20261207140405+00'00')", "/ModDate (D:20261207140405+00'00')"} {
		if !strings.Contains(info, want) {
			t.Errorf("Info ohne %q: %s", want, info)
		}
	}
	metaObj := objs[ref(t, cat, "/Metadata")]
	if !strings.Contains(metaObj, "/Type /Metadata /Subtype /XML") || strings.Contains(metaObj, "/Filter") {
		t.Errorf("Metadaten-Objekt: %.120s", metaObj)
	}
	meta := streamData(t, metaObj)
	if !bytes.HasPrefix(meta, []byte("<?xpacket begin=\"\xef\xbb\xbf\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>")) || !bytes.HasSuffix(meta, []byte(`<?xpacket end="w"?>`)) {
		t.Error("XMP-Paket unvollständig")
	}
	values := xmpValues(t, meta)
	for k, want := range map[string]string{
		"part": "3", "conformance": "B", "title": "Rechnung RE-2026-0001", "creator": "Müller & Söhne <GmbH>",
		"CreatorTool": "Billbird", "Producer": "Billbird", "CreateDate": "2026-12-07T14:04:05+00:00", "ModifyDate": "2026-12-07T14:04:05+00:00",
		"DocumentType": "INVOICE", "DocumentFileName": "factur-x.xml", "Version": "1.0", "ConformanceLevel": "EN 16931",
		"namespaceURI": "urn:factur-x:pdfa:CrossIndustryDocument:invoice:1p0#", "prefix": "fx",
	} {
		if values[k] != want {
			t.Errorf("XMP %s = %q, erwartet %q", k, values[k], want)
		}
	}

	// reproduzierbar
	if again := convert(t, Meta{Title: "Rechnung RE-2026-0001", Author: "Müller & Söhne <GmbH>", Created: when, FacturX: []byte(invoiceXML), Profile: "EN 16931"}); !bytes.Equal(out, again) {
		t.Error("zwei Läufe ergeben unterschiedliche Dateien")
	}
}

// xmpValues liest das XMP als XML (muss wohlgeformt sein) und sammelt den Text je Elementname.
func xmpValues(t *testing.T, data []byte) map[string]string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	out := map[string]string{}
	var stack []string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("XMP ist kein gültiges XML: %v", err)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			stack = append(stack, v.Name.Local)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			s := strings.TrimSpace(string(v))
			if s == "" || len(stack) == 0 {
				continue
			}
			name := stack[len(stack)-1]
			if name == "li" && len(stack) >= 3 {
				name = stack[len(stack)-3] // dc:title/rdf:Alt/rdf:li
			}
			if _, seen := out[name]; !seen {
				out[name] = s
			}
		}
	}
	return out
}

// Ohne E-Rechnung (z. B. Mahnschreiben): PDF/A-3 ohne Anhang und ohne Factur-X-Angaben.
func TestConvertWithoutAttachment(t *testing.T) {
	out := convert(t, Meta{Title: "1. Mahnung", Author: "Test GmbH", Created: when})
	objs, trailer := objects(t, out)
	cat := objs[ref(t, trailer, "/Root")]
	if strings.Contains(cat, "/AF") || strings.Contains(cat, "/EmbeddedFiles") || bytes.Contains(out, []byte("factur-x")) {
		t.Errorf("Anhang ohne E-Rechnung: %s", cat)
	}
	values := xmpValues(t, streamData(t, objs[ref(t, cat, "/Metadata")]))
	if values["part"] != "3" || values["conformance"] != "B" || values["title"] != "1. Mahnung" {
		t.Errorf("XMP: %v", values)
	}
}

func TestConvertRejectsBrokenInput(t *testing.T) {
	src := source(t)
	for name, data := range map[string][]byte{
		"leer":           nil,
		"kein PDF":       []byte("hallo"),
		"abgeschnitten":  src[:len(src)/2],
		"Offset falsch":  bytes.Replace(src, []byte("startxref\n"), []byte("startxref\n1"), 1),
		"Objekt fehlt":   bytes.Replace(src, []byte("2 0 obj"), []byte("2 0 xbj"), 1),
		"ohne Zeitpunkt": nil,
	} {
		m := Meta{Title: "x", Created: when}
		if name == "ohne Zeitpunkt" {
			data, m.Created = src, time.Time{}
		}
		if _, err := Convert(data, m); err == nil {
			t.Errorf("%s: kein Fehler", name)
		}
	}
}

// ICC-Profil: gültiger Kopf (Version 2.1, Monitor, RGB → XYZ), Tags innerhalb der Datei und ausgerichtet,
// Tonwertkurve nach IEC 61966-2-1 (Mitte 50 % → 21,4 %), Weißpunkt D50.
func TestSRGBProfile(t *testing.T) {
	p := SRGBProfile()
	be := binary.BigEndian
	if int(be.Uint32(p)) != len(p) || len(p)%4 != 0 {
		t.Fatalf("Größe %d, Datei %d", be.Uint32(p), len(p))
	}
	if be.Uint32(p[8:]) != 0x02100000 || string(p[12:16]) != "mntr" || string(p[16:20]) != "RGB " || string(p[20:24]) != "XYZ " || string(p[36:40]) != "acsp" {
		t.Fatalf("Kopf: % x", p[:40])
	}
	if be.Uint32(p[68:]) != 0xF6D6 || be.Uint32(p[72:]) != 0x10000 || be.Uint32(p[76:]) != 0xD32D {
		t.Errorf("Lichtart nicht D50: % x", p[68:80])
	}
	n := int(be.Uint32(p[128:]))
	tags := map[string][]byte{}
	for i := 0; i < n; i++ {
		e := p[132+12*i:]
		off, size := int(be.Uint32(e[4:])), int(be.Uint32(e[8:]))
		if off%4 != 0 || off < 132+12*n || off+size > len(p) {
			t.Fatalf("Tag %s: Offset %d, Größe %d", e[:4], off, size)
		}
		tags[string(e[:4])] = p[off : off+size]
	}
	for _, sig := range []string{"desc", "cprt", "wtpt", "rXYZ", "gXYZ", "bXYZ", "rTRC", "gTRC", "bTRC"} {
		if tags[sig] == nil {
			t.Errorf("Tag %s fehlt", sig)
		}
	}
	if !bytes.Contains(tags["desc"], []byte("sRGB IEC61966-2.1\x00")) {
		t.Error("Beschreibung")
	}
	// Summe der Primärfarben = Weißpunkt D50 (Y genau 1,0 bis auf Rundung)
	var y int64
	for _, sig := range []string{"rXYZ", "gXYZ", "bXYZ"} {
		y += int64(int32(be.Uint32(tags[sig][12:])))
	}
	if y < 65535 || y > 65537 {
		t.Errorf("Y-Summe %d", y)
	}
	c := tags["rTRC"]
	if string(c[:4]) != "curv" || be.Uint32(c[8:]) != 1024 {
		t.Fatalf("Kurve: % x", c[:12])
	}
	v := func(i int) int { return int(be.Uint16(c[12+2*i:])) }
	if v(0) != 0 || v(1023) != 65535 {
		t.Errorf("Endpunkte %d %d", v(0), v(1023))
	}
	for i := 1; i < 1024; i++ {
		if v(i) < v(i-1) {
			t.Fatalf("Kurve fällt bei %d", i)
		}
	}
	// i = 512 → 512/1023 = 0,50049; ((0,50049 + 0,055)/1,055)^2,4 = 0,21445 → 14054 von 65535
	if got := v(512); got < 14040 || got > 14070 {
		t.Errorf("Mitte: %d", got)
	}
	// linearer Teil: i = 10 → 0,009775/12,92 = 0,0007566 → 50
	if got := v(10); got != 50 {
		t.Errorf("linearer Teil: %d", got)
	}
}
