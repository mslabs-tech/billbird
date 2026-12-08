// Package pdfa macht aus einem mit fpdf erzeugten PDF ein PDF/A-3b (ISO 19005-3) und bettet bei Bedarf die
// E-Rechnung als factur-x.xml ein (ZUGFeRD 2 / Factur-X 1.0, Profil EN 16931).
//
// fpdf schreibt PDF 1.3 ohne Binärkommentar, ohne Dokument-ID, ohne XMP-Metadaten und ohne Ausgabeprofil. Dieses
// Paket übernimmt alle Objekte unverändert (Seiten, eingebettete Schriften, Bilder), ersetzt Katalog und
// Dokumentinfo und ergänzt:
//   - Kopf %PDF-1.7 mit Binärkommentar
//   - XMP-Metadaten (pdfaid part 3, conformance B; bei E-Rechnung das Factur-X-Erweiterungsschema)
//   - OutputIntent mit eingebettetem sRGB-ICC-Profil (fpdf zeichnet in DeviceRGB/DeviceGray)
//   - eingebettete Datei factur-x.xml mit /AFRelationship /Alternative, verknüpft über /AF und /Names
//   - Dokumentinfo, die genau den XMP-Angaben entspricht, und eine /ID im Trailer
//   - neue Querverweistabelle
package pdfa

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Meta sind die Dokumentangaben (Info-Wörterbuch und XMP).
type Meta struct {
	Title   string
	Author  string
	Created time.Time // Erstellungs- und Änderungszeitpunkt
	// FacturX ist das E-Rechnungs-XML (CII); leer = PDF/A-3 ohne Anhang.
	FacturX []byte
	// Profile ist die Factur-X-Profilbezeichnung im XMP (z. B. "EN 16931").
	Profile string
}

const (
	Producer       = "Billbird"
	AttachmentName = "factur-x.xml"
)

var (
	reStartXref = regexp.MustCompile(`startxref\s+(\d+)\s+%%EOF\s*$`)
	reXref      = regexp.MustCompile(`^xref\s+`)
	reSubsect   = regexp.MustCompile(`^(\d+) (\d+)\s+`)
	reEntry     = regexp.MustCompile(`^(\d{10}) (\d{5}) ([nf])\s{1,2}`)
	reRoot      = regexp.MustCompile(`/Root (\d+) 0 R`)
	reInfo      = regexp.MustCompile(`/Info (\d+) 0 R`)
	reSize      = regexp.MustCompile(`/Size (\d+)`)
	rePages     = regexp.MustCompile(`/Pages (\d+) 0 R`)
)

// Convert wandelt die Ausgabe von fpdf nach PDF/A-3b.
func Convert(pdf []byte, m Meta) ([]byte, error) {
	objs, root, info, size, err := parse(pdf)
	if err != nil {
		return nil, err
	}
	catalog, ok := objs[root]
	if !ok {
		return nil, errors.New("pdfa: Katalog fehlt")
	}
	pm := rePages.FindSubmatch(catalog)
	if pm == nil {
		return nil, errors.New("pdfa: Seitenbaum fehlt im Katalog")
	}
	pages := string(pm[1])
	if info == 0 {
		info = size
		size++
	}
	if m.Created.IsZero() {
		return nil, errors.New("pdfa: Erstellungszeitpunkt fehlt")
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offsets := map[int]int{}
	nums := make([]int, 0, len(objs))
	for n := range objs {
		if n != root && n != info {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	for _, n := range nums {
		offsets[n] = out.Len()
		out.Write(objs[n])
	}
	next := size
	add := func(body string) int {
		n := next
		next++
		offsets[n] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", n, body)
		return n
	}
	addStream := func(dict string, data []byte, compress bool) int {
		if compress {
			var z bytes.Buffer
			zw := zlib.NewWriter(&z)
			zw.Write(data)
			zw.Close()
			data = z.Bytes()
			dict += " /Filter /FlateDecode"
		}
		n := next
		next++
		offsets[n] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n<<%s /Length %d>>\nstream\n", n, dict, len(data))
		out.Write(data)
		out.WriteString("\nendstream\nendobj\n")
		return n
	}

	created := m.Created.UTC().Truncate(time.Second)
	pdfDate := "D:" + created.Format("20060102150405") + "+00'00'"

	icc := addStream(" /N 3", SRGBProfile(), true)
	intent := add(fmt.Sprintf("<< /Type /OutputIntent /S /GTS_PDFA1 /OutputConditionIdentifier (sRGB IEC61966-2.1) /Info (sRGB IEC61966-2.1) /DestOutputProfile %d 0 R >>", icc))
	meta := addStream(" /Type /Metadata /Subtype /XML", xmp(m, created), false)
	extra := ""
	if len(m.FacturX) > 0 {
		file := addStream(fmt.Sprintf(" /Type /EmbeddedFile /Subtype /text#2Fxml /Params << /ModDate (%s) /Size %d >>", pdfDate, len(m.FacturX)), m.FacturX, true)
		spec := add(fmt.Sprintf("<< /Type /Filespec /F (%s) /UF %s /Desc %s /AFRelationship /Alternative /EF << /F %d 0 R /UF %d 0 R >> >>",
			AttachmentName, textString(AttachmentName), textString("E-Rechnung (Factur-X/ZUGFeRD, EN 16931)"), file, file))
		extra = fmt.Sprintf(" /AF [%d 0 R] /Names << /EmbeddedFiles << /Names [(%s) %d 0 R] >> >>", spec, AttachmentName, spec)
	}
	offsets[info] = out.Len()
	fmt.Fprintf(&out, "%d 0 obj\n<< /Title %s /Author %s /Creator %s /Producer %s /CreationDate (%s) /ModDate (%s) >>\nendobj\n",
		info, textString(m.Title), textString(m.Author), textString(Producer), textString(Producer), pdfDate, pdfDate)
	offsets[root] = out.Len()
	fmt.Fprintf(&out, "%d 0 obj\n<< /Type /Catalog /Pages %s 0 R /Metadata %d 0 R /OutputIntents [%d 0 R]%s >>\nendobj\n",
		root, pages, meta, intent, extra)

	// Querverweistabelle: alle Nummern von 0 bis next-1 müssen belegt sein
	sum := sha256.Sum256(out.Bytes())
	id := hex.EncodeToString(sum[:16])
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", next)
	for n := 1; n < next; n++ {
		off, ok := offsets[n]
		if !ok {
			return nil, fmt.Errorf("pdfa: Objekt %d fehlt", n)
		}
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R /ID [<%s> <%s>] >>\nstartxref\n%d\n%%%%EOF\n",
		next, root, info, id, id, xref)
	return out.Bytes(), nil
}

// parse liest die Objekte über die Querverweistabelle. Jedes Objekt reicht von seinem Offset bis zum
// nächsten Objekt bzw. bis zur Tabelle; so bleiben Datenströme Byte für Byte erhalten.
func parse(pdf []byte) (objs map[int][]byte, root, info, size int, err error) {
	sm := reStartXref.FindSubmatch(pdf)
	if sm == nil {
		return nil, 0, 0, 0, errors.New("pdfa: startxref fehlt")
	}
	xref, _ := strconv.Atoi(string(sm[1]))
	if xref <= 0 || xref >= len(pdf) || !reXref.Match(pdf[xref:]) {
		return nil, 0, 0, 0, errors.New("pdfa: Querverweistabelle nicht gefunden (nur klassische Tabellen werden unterstützt)")
	}
	rest := pdf[xref+len(reXref.Find(pdf[xref:])):]
	type ent struct{ n, off int }
	var ents []ent
	for {
		h := reSubsect.FindSubmatch(rest)
		if h == nil {
			break
		}
		first, _ := strconv.Atoi(string(h[1]))
		count, _ := strconv.Atoi(string(h[2]))
		rest = rest[len(h[0]):]
		for k := 0; k < count; k++ {
			e := reEntry.FindSubmatch(rest)
			if e == nil {
				return nil, 0, 0, 0, errors.New("pdfa: Querverweistabelle fehlerhaft")
			}
			rest = rest[len(e[0]):]
			if string(e[3]) == "n" {
				off, _ := strconv.Atoi(string(e[1]))
				ents = append(ents, ent{first + k, off})
			}
		}
	}
	if !bytes.HasPrefix(rest, []byte("trailer")) {
		return nil, 0, 0, 0, errors.New("pdfa: Trailer fehlt")
	}
	trailer := rest
	if i := bytes.Index(trailer, []byte("startxref")); i >= 0 {
		trailer = trailer[:i]
	}
	r, s := reRoot.FindSubmatch(trailer), reSize.FindSubmatch(trailer)
	if r == nil || s == nil {
		return nil, 0, 0, 0, errors.New("pdfa: /Root oder /Size fehlt im Trailer")
	}
	root, _ = strconv.Atoi(string(r[1]))
	size, _ = strconv.Atoi(string(s[1]))
	if im := reInfo.FindSubmatch(trailer); im != nil {
		info, _ = strconv.Atoi(string(im[1]))
	}
	sort.Slice(ents, func(a, b int) bool { return ents[a].off < ents[b].off })
	objs = map[int][]byte{}
	for k, e := range ents {
		end := xref
		if k+1 < len(ents) {
			end = ents[k+1].off
		}
		if e.off <= 0 || e.off >= end || end > len(pdf) {
			return nil, 0, 0, 0, fmt.Errorf("pdfa: Offset von Objekt %d ungültig", e.n)
		}
		body := pdf[e.off:end]
		if !bytes.HasPrefix(body, []byte(fmt.Sprintf("%d 0 obj", e.n))) || !bytes.Contains(body, []byte("endobj")) {
			return nil, 0, 0, 0, fmt.Errorf("pdfa: Objekt %d nicht am angegebenen Offset", e.n)
		}
		objs[e.n] = body
	}
	for n := 1; n < size; n++ {
		if _, ok := objs[n]; !ok && n != info && n != root {
			return nil, 0, 0, 0, fmt.Errorf("pdfa: Objekt %d fehlt", n)
		}
	}
	return objs, root, info, size, nil
}

// textString kodiert einen Text als PDF-Textstring (UTF-16BE mit BOM, hexadezimal).
func textString(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return b.String()
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func xmp(m Meta, created time.Time) []byte {
	date := created.Format("2006-01-02T15:04:05") + "+00:00"
	var b strings.Builder
	b.WriteString("<?xpacket begin=\"\xef\xbb\xbf\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\n")
	b.WriteString(`<x:xmpmeta xmlns:x="adobe:ns:meta/">
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
<rdf:Description rdf:about="" xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/">
  <pdfaid:part>3</pdfaid:part>
  <pdfaid:conformance>B</pdfaid:conformance>
</rdf:Description>
<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/">
  <dc:format>application/pdf</dc:format>
  <dc:title><rdf:Alt><rdf:li xml:lang="x-default">` + xmlEscape(m.Title) + `</rdf:li></rdf:Alt></dc:title>
  <dc:creator><rdf:Seq><rdf:li>` + xmlEscape(m.Author) + `</rdf:li></rdf:Seq></dc:creator>
</rdf:Description>
<rdf:Description rdf:about="" xmlns:xmp="http://ns.adobe.com/xap/1.0/">
  <xmp:CreatorTool>` + Producer + `</xmp:CreatorTool>
  <xmp:CreateDate>` + date + `</xmp:CreateDate>
  <xmp:ModifyDate>` + date + `</xmp:ModifyDate>
  <xmp:MetadataDate>` + date + `</xmp:MetadataDate>
</rdf:Description>
<rdf:Description rdf:about="" xmlns:pdf="http://ns.adobe.com/pdf/1.3/">
  <pdf:Producer>` + Producer + `</pdf:Producer>
</rdf:Description>
`)
	if len(m.FacturX) > 0 {
		b.WriteString(`<rdf:Description rdf:about="" xmlns:fx="urn:factur-x:pdfa:CrossIndustryDocument:invoice:1p0#">
  <fx:DocumentType>INVOICE</fx:DocumentType>
  <fx:DocumentFileName>` + AttachmentName + `</fx:DocumentFileName>
  <fx:Version>1.0</fx:Version>
  <fx:ConformanceLevel>` + xmlEscape(m.Profile) + `</fx:ConformanceLevel>
</rdf:Description>
<rdf:Description rdf:about="" xmlns:pdfaExtension="http://www.aiim.org/pdfa/ns/extension/"
  xmlns:pdfaSchema="http://www.aiim.org/pdfa/ns/schema#" xmlns:pdfaProperty="http://www.aiim.org/pdfa/ns/property#">
  <pdfaExtension:schemas><rdf:Bag><rdf:li rdf:parseType="Resource">
    <pdfaSchema:schema>Factur-X PDFA Extension Schema</pdfaSchema:schema>
    <pdfaSchema:namespaceURI>urn:factur-x:pdfa:CrossIndustryDocument:invoice:1p0#</pdfaSchema:namespaceURI>
    <pdfaSchema:prefix>fx</pdfaSchema:prefix>
    <pdfaSchema:property><rdf:Seq>
      <rdf:li rdf:parseType="Resource"><pdfaProperty:name>DocumentFileName</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>name of the embedded XML invoice file</pdfaProperty:description></rdf:li>
      <rdf:li rdf:parseType="Resource"><pdfaProperty:name>DocumentType</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>INVOICE</pdfaProperty:description></rdf:li>
      <rdf:li rdf:parseType="Resource"><pdfaProperty:name>Version</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>The actual version of the Factur-X XML schema</pdfaProperty:description></rdf:li>
      <rdf:li rdf:parseType="Resource"><pdfaProperty:name>ConformanceLevel</pdfaProperty:name><pdfaProperty:valueType>Text</pdfaProperty:valueType><pdfaProperty:category>external</pdfaProperty:category><pdfaProperty:description>The conformance level of the embedded Factur-X data</pdfaProperty:description></rdf:li>
    </rdf:Seq></pdfaSchema:property>
  </rdf:li></rdf:Bag></pdfaExtension:schemas>
</rdf:Description>
`)
	}
	b.WriteString("</rdf:RDF>\n</x:xmpmeta>\n")
	// Füllraum für spätere Bearbeitung in place (üblich, nicht vorgeschrieben)
	b.WriteString(strings.Repeat(strings.Repeat(" ", 99)+"\n", 20))
	b.WriteString(`<?xpacket end="w"?>`)
	return []byte(b.String())
}
