package web

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"billbird/internal/money"
	"billbird/internal/store"
)

// Kunden und Lieferanten als CSV: Export und Import verwenden dieselben Spalten, sodass sich ein
// Export unverändert wieder einlesen lässt. Import auch aus anderen Programmen: Spalten werden am
// Namen erkannt (Groß/klein, Leer- und Satzzeichen egal, gängige Bezeichnungen), Trennzeichen
// Semikolon, Komma oder Tab, Zeichensatz UTF-8 oder Windows-1252.

var customerCSVHead = []string{"Nummer", "Name", "Ansprechpartner", "Straße", "PLZ", "Ort", "Land", "E-Mail", "USt-IdNr.",
	"Leitweg-ID", "Notizen", "Archiviert", "Zahlungsziel (Tage)", "Skonto (%)", "Skontofrist (Tage)"}

var supplierCSVHead = []string{"Nummer", "Name", "Ansprechpartner", "Straße", "PLZ", "Ort", "Land", "E-Mail", "Telefon",
	"USt-IdNr.", "IBAN", "Notizen", "Archiviert"}

// csvColumns ordnet normalisierte Spaltennamen einem Feld zu.
var csvColumns = map[string]string{
	"nummer": "number", "nr": "number", "kundennummer": "number", "kundennr": "number", "lieferantennummer": "number", "lieferantennr": "number",
	"name": "name", "firma": "name", "firmenname": "name", "kunde": "name", "lieferant": "name",
	"ansprechpartner": "contact", "kontakt": "contact",
	"straße": "street", "strasse": "street", "adresse": "street", "anschrift": "street",
	"plz": "zip", "postleitzahl": "zip",
	"ort": "city", "stadt": "city",
	"land": "country", "ländercode": "country", "laendercode": "country",
	"email": "email", "emailadresse": "email", "mail": "email",
	"telefon": "phone", "tel": "phone", "telefonnummer": "phone",
	"ustidnr": "vatid", "ustid": "vatid", "umsatzsteueridentifikationsnummer": "vatid",
	"leitwegid": "buyerref", "käuferreferenz": "buyerref",
	"iban":    "iban",
	"notizen": "notes", "notiz": "notes", "bemerkung": "notes", "bemerkungen": "notes",
	"archiviert":       "archived",
	"zahlungszieltage": "paymentdays", "zahlungsziel": "paymentdays",
	"skonto": "skonto", "skontoprozent": "skonto",
	"skontofristtage": "skontodays", "skontofrist": "skontodays",
}

func normalizeHeader(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(h) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// win1252 sind die Zeichen 0x80–0x9F in Windows-1252 (der Rest entspricht Latin-1).
var win1252 = [32]rune{'€', 0xFFFD, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0xFFFD, 'Ž', 0xFFFD,
	0xFFFD, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0xFFFD, 'ž', 'Ÿ'}

func decodeText(b []byte) string {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c >= 0x80 && c < 0xA0:
			sb.WriteRune(win1252[c-0x80])
		default:
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

// csvRow ist eine Datenzeile mit ihren Feldern und der Zeilennummer in der Datei.
type csvRow struct {
	Line   int
	Fields map[string]string
}

const (
	maxContactFile = 2 << 20
	maxContactRows = 5000
)

// readContactCSV liest eine Kunden- oder Lieferantendatei; unknown nennt nicht erkannte Spalten.
func readContactCSV(data []byte) (rows []csvRow, unknown []string, err error) {
	return readCSV(data, csvColumns, "name", "Name")
}

// readCSV liest eine CSV-Datei mit Kopfzeile; columns ordnet normalisierte Spaltennamen Feldern zu, die Spalte
// für das Feld need (im Export: needLabel) muss vorhanden sein.
func readCSV(data []byte, columns map[string]string, need, needLabel string) (rows []csvRow, unknown []string, err error) {
	text := decodeText(data)
	first, _, _ := strings.Cut(text, "\n")
	sep := ';'
	if strings.Count(first, ",") > strings.Count(first, string(sep)) {
		sep = ','
	}
	if strings.Count(first, "\t") > strings.Count(first, string(sep)) {
		sep = '\t'
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma, r.FieldsPerRecord, r.TrimLeadingSpace = sep, -1, true
	head, err := r.Read()
	if err != nil {
		return nil, nil, errors.New("die Datei ist leer oder keine CSV-Datei")
	}
	cols := make([]string, len(head))
	hasName := false
	for i, h := range head {
		if f, ok := columns[normalizeHeader(h)]; ok {
			cols[i] = f
			hasName = hasName || f == need
		} else if strings.TrimSpace(h) != "" {
			unknown = append(unknown, strings.TrimSpace(h))
		}
	}
	if !hasName {
		return nil, nil, fmt.Errorf("Spalte „%s“ fehlt in der ersten Zeile", needLabel)
	}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		line, _ := r.FieldPos(0)
		if err != nil {
			return nil, nil, fmt.Errorf("Zeile %d: %v", line, err)
		}
		row := csvRow{Line: line, Fields: map[string]string{}}
		empty := true
		for i, v := range rec {
			if i < len(cols) && cols[i] != "" {
				v = strings.TrimSpace(v)
				// von unserem Export entschärfte Formeln ('=…) wieder herstellen
				if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@", rune(v[1])) {
					v = v[1:]
				}
				row.Fields[cols[i]] = v
				empty = empty && v == ""
			}
		}
		if empty {
			continue
		}
		if len(rows) == maxContactRows {
			return nil, nil, fmt.Errorf("mehr als %d Zeilen – bitte aufteilen", maxContactRows)
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, nil, errors.New("keine Datenzeilen gefunden")
	}
	return rows, unknown, nil
}

// parseYesNo liest die Spalte „Archiviert“.
func parseYesNo(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "nein", "0", "false", "n":
		return false, nil
	case "ja", "1", "true", "x", "j", "y", "yes":
		return true, nil
	}
	return false, fmt.Errorf("„Archiviert“: ja oder nein statt „%s“", v)
}

// customerFromCSV liest einen Kunden aus einer Zeile (Zahlungsbedingungen: leer = Vorgabe).
func customerFromCSV(f map[string]string) (store.Customer, error) {
	c := store.Customer{Number: f["number"], Name: f["name"], Contact: f["contact"], Street: f["street"], Zip: f["zip"], City: f["city"],
		Country: f["country"], Email: f["email"], VatID: f["vatid"], BuyerRef: f["buyerref"], Notes: f["notes"]}
	var err error
	if c.Archived, err = parseYesNo(f["archived"]); err != nil {
		return c, err
	}
	if v := f["paymentdays"]; v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 365 {
			return c, fmt.Errorf("Zahlungsziel: 0 bis 365 Tage oder leer statt „%s“", v)
		}
		c.OwnPaymentDays, c.PaymentDays = true, n
	}
	switch v := strings.ToLower(f["skonto"]); v {
	case "":
	case "kein", "keins", "keines", "nein", "0":
		c.SkontoMode = "none"
	default:
		bp, err := parsePercent(v)
		if err != nil {
			return c, fmt.Errorf("Skonto „%s“ %v", f["skonto"], err)
		}
		days, err := strconv.Atoi(f["skontodays"])
		if err != nil {
			return c, fmt.Errorf("Skontofrist in Tagen fehlt oder ist ungültig („%s“)", f["skontodays"])
		}
		c.SkontoMode, c.SkontoBP, c.SkontoDays = "own", bp, days
	}
	return c, nil
}

func supplierFromCSV(f map[string]string) (store.Supplier, error) {
	x := store.Supplier{Number: f["number"], Name: f["name"], Contact: f["contact"], Street: f["street"], Zip: f["zip"], City: f["city"],
		Country: f["country"], Email: f["email"], Phone: f["phone"], VatID: f["vatid"], IBAN: f["iban"], Notes: f["notes"]}
	var err error
	x.Archived, err = parseYesNo(f["archived"])
	return x, err
}

func yesNo(b bool) string {
	if b {
		return "ja"
	}
	return ""
}

func writeCSV(w http.ResponseWriter, name string, head []string, rows [][]string) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write(head)
	for _, r := range rows {
		for i := range r {
			r[i] = csvSafe(r[i])
		}
		cw.Write(r)
	}
	cw.Flush()
	return cw.Error()
}

func (s *Server) customerExport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	list, err := s.st.Customers(true, "")
	if err != nil {
		return err
	}
	var rows [][]string
	for _, c := range list {
		pd, sk, sd := "", "", ""
		if c.OwnPaymentDays {
			pd = strconv.Itoa(c.PaymentDays)
		}
		switch c.SkontoMode {
		case "none":
			sk = "kein"
		case "own":
			sk, sd = money.FormatTrim(c.SkontoBP, 2), strconv.Itoa(c.SkontoDays)
		}
		rows = append(rows, []string{c.Number, c.Name, c.Contact, c.Street, c.Zip, c.City, c.Country, c.Email, c.VatID, c.BuyerRef,
			c.Notes, yesNo(c.Archived), pd, sk, sd})
	}
	return writeCSV(w, "kunden.csv", customerCSVHead, rows)
}

func (s *Server) supplierExport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	list, err := s.st.Suppliers(true, "", 0)
	if err != nil {
		return err
	}
	var rows [][]string
	for _, x := range list {
		rows = append(rows, []string{x.Number, x.Name, x.Contact, x.Street, x.Zip, x.City, x.Country, x.Email, x.Phone, x.VatID, x.IBAN,
			x.Notes, yesNo(x.Archived)})
	}
	return writeCSV(w, "lieferanten.csv", supplierCSVHead, rows)
}

// readContactUpload liest die hochgeladene CSV-Datei (höchstens maxContactFile).
func readContactUpload(r *http.Request) ([]byte, error) {
	f, _, err := r.FormFile("file")
	if err != nil {
		return nil, errors.New("bitte eine Datei auswählen")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxContactFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxContactFile {
		return nil, errors.New("die Datei ist größer als 2 MB")
	}
	return data, nil
}

// importMessage fasst das Ergebnis für die Meldung zusammen.
func importMessage(kind string, res store.ImportResult, unknown []string) string {
	msg := fmt.Sprintf("%d %s angelegt", res.Created, kind)
	if n := len(res.Skipped); n > 0 {
		shown := res.Skipped[:min(n, 5)]
		msg += fmt.Sprintf(", %d übersprungen (schon vorhanden): %s", n, strings.Join(shown, "; "))
		if n > 5 {
			msg += " …"
		}
	}
	msg += "."
	if len(unknown) > 0 {
		msg += " Nicht verwendete Spalten: " + strings.Join(unknown, ", ") + "."
	}
	return msg
}

func rowErrors(bad []store.ImportRowError) string {
	parts := make([]string, len(bad))
	for i, e := range bad {
		parts[i] = e.Error()
	}
	return "Nichts importiert – bitte die Datei korrigieren: " + strings.Join(parts, " · ")
}

func (s *Server) customerImport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	data, err := readContactUpload(r)
	if err != nil {
		return s.redirect(w, r, rs, "/customers", "Import: "+err.Error())
	}
	rows, unknown, err := readContactCSV(data)
	if err != nil {
		return s.redirect(w, r, rs, "/customers", "Import: "+err.Error())
	}
	var in []store.ImportCustomer
	var bad []store.ImportRowError
	for _, row := range rows {
		c, err := customerFromCSV(row.Fields)
		if err != nil {
			bad = append(bad, store.ImportRowError{Line: row.Line, Msg: err.Error()})
			continue
		}
		in = append(in, store.ImportCustomer{Line: row.Line, Customer: c})
	}
	if len(bad) > 0 {
		return s.redirect(w, r, rs, "/customers", rowErrors(bad[:min(len(bad), 20)]))
	}
	res, bad, err := s.st.ImportCustomers(in)
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		return s.redirect(w, r, rs, "/customers", rowErrors(bad))
	}
	s.st.Audit(rs.user.Username, "kunden importiert", "", 0, fmt.Sprintf("%d angelegt, %d übersprungen", res.Created, len(res.Skipped)))
	return s.redirect(w, r, rs, "/customers", importMessage("Kunde(n)", res, unknown))
}

func (s *Server) supplierImport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	data, err := readContactUpload(r)
	if err != nil {
		return s.redirect(w, r, rs, "/suppliers", "Import: "+err.Error())
	}
	rows, unknown, err := readContactCSV(data)
	if err != nil {
		return s.redirect(w, r, rs, "/suppliers", "Import: "+err.Error())
	}
	var in []store.ImportSupplier
	var bad []store.ImportRowError
	for _, row := range rows {
		x, err := supplierFromCSV(row.Fields)
		if err != nil {
			bad = append(bad, store.ImportRowError{Line: row.Line, Msg: err.Error()})
			continue
		}
		in = append(in, store.ImportSupplier{Line: row.Line, Supplier: x})
	}
	if len(bad) > 0 {
		return s.redirect(w, r, rs, "/suppliers", rowErrors(bad[:min(len(bad), 20)]))
	}
	res, bad, err := s.st.ImportSuppliers(in)
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		return s.redirect(w, r, rs, "/suppliers", rowErrors(bad))
	}
	s.st.Audit(rs.user.Username, "lieferanten importiert", "", 0, fmt.Sprintf("%d angelegt, %d übersprungen", res.Created, len(res.Skipped)))
	return s.redirect(w, r, rs, "/suppliers", importMessage("Lieferant(en)", res, unknown))
}
