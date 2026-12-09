// Package bank liest Kontoauszüge: CSV-Exporte aus dem Online-Banking
// (FYRST/Postbank, Sparkasse, DKB, ... – Spalten werden am Namen erkannt)
// und CAMT.052/053-XML.
package bank

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"billbird/internal/money"
)

type Transaction struct {
	BookingDate  string // YYYY-MM-DD
	ValueDate    string
	AmountCents  int64 // positiv = Eingang
	Currency     string
	Counterparty string
	IBAN         string
	Purpose      string
	Key          string // Schlüssel gegen Doppelimporte
}

var ErrFormat = errors.New("Dateiformat nicht erkannt: erwartet wird ein CSV-Export (mit Spalten wie Buchungstag, Betrag, Verwendungszweck) oder eine CAMT.053-XML-Datei")

// Parse erkennt das Format am Inhalt.
func Parse(data []byte) ([]Transaction, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var txs []Transaction
	var err error
	prefix := ""
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		txs, err = ParseCAMT(data)
		prefix = "camt:"
	} else {
		txs, err = ParseCSV(data)
	}
	if err != nil {
		return nil, err
	}
	AssignKeys(txs, prefix)
	return txs, nil
}

// KeySource nennt die Quelle eines Schlüssels: "api" (automatischer Abruf),
// "camt" oder "csv". Innerhalb einer Quelle sind die Schlüssel stabil; zwischen
// den Quellen gleicht store.ImportTransactions die Buchungen inhaltlich ab.
func KeySource(key string) string {
	switch {
	case strings.HasPrefix(key, "eb:"), strings.HasPrefix(key, "ebh:"):
		return "api"
	case strings.HasPrefix(key, "camt:"):
		return "camt"
	}
	return "csv"
}

// AssignKeys vergibt Schlüssel gegen Doppelimporte an Buchungen ohne eigenen
// Schlüssel. Gleiche Buchungen innerhalb einer Datei werden durchgezählt, damit
// zwei echte gleiche Zahlungen am selben Tag beide erhalten bleiben.
func AssignKeys(txs []Transaction, prefix string) {
	seen := map[string]int{}
	for i := range txs {
		t := &txs[i]
		if t.Key != "" {
			continue
		}
		h := sha256.Sum256([]byte(strings.Join([]string{
			t.BookingDate, fmt.Sprint(t.AmountCents), strings.ToUpper(t.IBAN),
			squash(t.Purpose), squash(t.Counterparty),
		}, "|")))
		base := hex.EncodeToString(h[:16])
		t.Key = fmt.Sprintf("%s%s:%d", prefix, base, seen[base])
		seen[base]++
	}
}

// squash entfernt Leerraum und Groß/Kleinschreibung, damit unterschiedliche
// Zeilenumbrüche im Verwendungszweck nicht zu Doppelimporten führen.
func squash(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

// ---------- CSV ----------

func toUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	// Windows-1252 / ISO-8859-1
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c == 0x80:
			sb.WriteRune('€')
		case c < 0x80 || c >= 0xa0:
			sb.WriteRune(rune(c))
		default:
			sb.WriteRune('?')
		}
	}
	return sb.String()
}

func ParseCSV(data []byte) ([]Transaction, error) {
	text := strings.ReplaceAll(toUTF8(data), "\r\n", "\n")
	head := text
	if len(head) > 4000 {
		head = head[:4000]
	}
	comma := ';'
	if strings.Count(head, "\t") > strings.Count(head, ";") {
		comma = '\t'
	} else if strings.Count(head, ",") > 3*strings.Count(head, ";") {
		comma = ','
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = comma
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV nicht lesbar: %w", err)
	}

	hdr := -1
	for i, rec := range records {
		for _, c := range rec {
			if isBookingHeader(norm(c)) {
				hdr = i
				break
			}
		}
		if hdr >= 0 {
			break
		}
	}
	if hdr < 0 {
		return nil, ErrFormat
	}
	h := make([]string, len(records[hdr]))
	for i, c := range records[hdr] {
		h[i] = norm(c)
	}
	find := func(pred func(string) bool) int {
		for i, c := range h {
			if pred(c) {
				return i
			}
		}
		return -1
	}
	cBook := find(isBookingHeader)
	cValue := find(func(s string) bool {
		return s == "wert" || s == "valuta" || strings.HasPrefix(s, "wertstellung") || strings.HasPrefix(s, "valutadatum")
	})
	cAmount := find(func(s string) bool {
		return s == "betrag" || strings.HasPrefix(s, "betrag (") || s == "umsatz" || s == "betrag (€)"
	})
	if cAmount < 0 {
		cAmount = find(func(s string) bool { return strings.HasPrefix(s, "betrag") })
	}
	cSoll := find(func(s string) bool { return s == "soll" || strings.HasPrefix(s, "soll ") })
	cHaben := find(func(s string) bool { return s == "haben" || strings.HasPrefix(s, "haben ") })
	cName := find(func(s string) bool {
		for _, k := range []string{"zahlungsbeteiligter", "begünstigter", "auftraggeber", "zahlungsempfänger", "zahlungspflichtige", "empfänger", "gegenpartei", "beguenstigter"} {
			if strings.Contains(s, k) && !strings.Contains(s, "iban") && !strings.Contains(s, "konto") {
				return true
			}
		}
		return s == "name"
	})
	cIBAN := find(func(s string) bool {
		return strings.Contains(s, "iban") && (strings.Contains(s, "zahlungsbeteiligter") || strings.Contains(s, "gegen") || strings.Contains(s, "empfänger") || strings.Contains(s, "auftraggeber"))
	})
	if cIBAN < 0 {
		cIBAN = find(func(s string) bool {
			return (strings.Contains(s, "iban") || s == "kontonummer") && !strings.Contains(s, "auftragskonto") && !strings.Contains(s, "eigen")
		})
	}
	cPurpose := find(func(s string) bool { return strings.Contains(s, "verwendungszweck") })
	if cPurpose < 0 {
		cPurpose = find(func(s string) bool { return s == "buchungstext" || s == "beschreibung" || s == "umsatztext" })
	}
	cCur := find(func(s string) bool { return s == "währung" || s == "waehrung" || s == "whrg" || s == "währung (iso)" })
	if cBook < 0 || (cAmount < 0 && cSoll < 0 && cHaben < 0) {
		return nil, ErrFormat
	}

	get := func(rec []string, i int) string {
		if i < 0 || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	// Zahlenformat der Datei: Kommt in den Beträgen irgendwo ein Komma vor, ist sie
	// deutsch formatiert und der Punkt ist Tausendertrenner („-2.000“ = -2000 €,
	// so schreibt z. B. FYRST runde Beträge). Sonst gilt der Punkt als Dezimaltrenner.
	german := false
	for _, rec := range records[hdr+1:] {
		for _, c := range []int{cAmount, cSoll, cHaben} {
			if strings.Contains(get(rec, c), ",") {
				german = true
			}
		}
	}
	parseAmount := money.Parse
	if german {
		parseAmount = money.ParseGerman
	}
	var out []Transaction
	for _, rec := range records[hdr+1:] {
		date, ok := parseDate(get(rec, cBook))
		if !ok {
			continue // Leer-, Summen- oder Saldozeilen
		}
		// Ein unlesbarer Betrag bricht den Import ab: lieber gar nichts als eine fehlende Buchung.
		var amount int64
		bad := func(s string, err error) error {
			return fmt.Errorf("Buchung vom %s: Betrag %q nicht lesbar (%v)", date, s, err)
		}
		if cAmount >= 0 {
			s := get(rec, cAmount)
			if s == "" {
				continue // z. B. Zwischenüberschrift mit Datum
			}
			v, err := parseAmount(s, 2)
			if err != nil {
				return nil, bad(s, err)
			}
			amount = v
		} else {
			if s := get(rec, cHaben); s != "" {
				v, err := parseAmount(s, 2)
				if err != nil {
					return nil, bad(s, err)
				}
				amount += abs(v)
			}
			if s := get(rec, cSoll); s != "" {
				v, err := parseAmount(s, 2)
				if err != nil {
					return nil, bad(s, err)
				}
				amount -= abs(v)
			}
		}
		vdate, _ := parseDate(get(rec, cValue))
		cur := strings.ToUpper(get(rec, cCur))
		if cur == "" || cur == "€" {
			cur = "EUR"
		}
		out = append(out, Transaction{
			BookingDate:  date,
			ValueDate:    vdate,
			AmountCents:  amount,
			Currency:     cur,
			Counterparty: get(rec, cName),
			IBAN:         strings.ToUpper(strings.ReplaceAll(get(rec, cIBAN), " ", "")),
			Purpose:      strings.Join(strings.Fields(get(rec, cPurpose)), " "),
		})
	}
	if len(out) == 0 {
		return nil, errors.New("keine Buchungen in der Datei gefunden")
	}
	return out, nil
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func norm(s string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(s), "\"'"))
}

func isBookingHeader(s string) bool {
	return s == "buchungstag" || s == "buchungsdatum" || s == "buchung" || s == "datum" || strings.HasPrefix(s, "buchungstag")
}

func parseDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"02.01.2006", "2.1.2006", "02.01.06", "2006-01-02", "2.1.06"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// ---------- CAMT.052 / CAMT.053 ----------

type camtDoc struct {
	Stmts []camtStmt `xml:"BkToCstmrStmt>Stmt"`
	Rpts  []camtStmt `xml:"BkToCstmrAcctRpt>Rpt"`
}

type camtStmt struct {
	Entries []camtEntry `xml:"Ntry"`
}

type camtDate struct {
	Dt   string `xml:"Dt"`
	DtTm string `xml:"DtTm"`
}

// date liefert das Datum als JJJJ-MM-TT, "" wenn keins angegeben ist. ok ist false, wenn ein angegebenes
// Datum ungültig ist (z. B. 2026-02-29): Es darf nicht ungeprüft gespeichert werden.
func (d camtDate) date() (string, bool) {
	s := strings.TrimSpace(d.Dt)
	if s == "" {
		s = strings.TrimSpace(d.DtTm)
		if len(s) > 10 {
			s = s[:10]
		}
	}
	if s == "" {
		return "", true
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01-02"), true
}

type camtParty struct {
	Nm    string `xml:"Nm"`
	PtyNm string `xml:"Pty>Nm"`
}

func (p camtParty) name() string {
	if p.Nm != "" {
		return p.Nm
	}
	return p.PtyNm
}

type camtEntry struct {
	Amt struct {
		Value string `xml:",chardata"`
		Ccy   string `xml:"Ccy,attr"`
	} `xml:"Amt"`
	CdtDbtInd    string   `xml:"CdtDbtInd"`
	BookgDt      camtDate `xml:"BookgDt"`
	ValDt        camtDate `xml:"ValDt"`
	AddtlNtryInf string   `xml:"AddtlNtryInf"`
	TxDtls       []struct {
		Dbtr     camtParty `xml:"RltdPties>Dbtr"`
		Cdtr     camtParty `xml:"RltdPties>Cdtr"`
		DbtrAcct string    `xml:"RltdPties>DbtrAcct>Id>IBAN"`
		CdtrAcct string    `xml:"RltdPties>CdtrAcct>Id>IBAN"`
		Ustrd    []string  `xml:"RmtInf>Ustrd"`
	} `xml:"NtryDtls>TxDtls"`
}

func ParseCAMT(data []byte) ([]Transaction, error) {
	var doc camtDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("XML nicht lesbar: %w", err)
	}
	var out []Transaction
	for _, st := range append(doc.Stmts, doc.Rpts...) {
		for _, e := range st.Entries {
			book, okBook := e.BookgDt.date()
			val, okVal := e.ValDt.date()
			if !okBook || !okVal {
				return nil, fmt.Errorf("Buchung über %q: Datum %q nicht lesbar", e.Amt.Value, strings.TrimSpace(e.BookgDt.Dt+e.BookgDt.DtTm+" "+e.ValDt.Dt+e.ValDt.DtTm))
			}
			amt, err := money.ParseDecimal(e.Amt.Value, 2)
			if err != nil {
				return nil, fmt.Errorf("Buchung vom %s: Betrag %q nicht lesbar", book, e.Amt.Value)
			}
			credit := e.CdtDbtInd == "CRDT"
			if !credit {
				amt = -abs(amt)
			}
			t := Transaction{
				BookingDate: book,
				ValueDate:   val,
				AmountCents: amt,
				Currency:    strings.ToUpper(e.Amt.Ccy),
			}
			if t.Currency == "" {
				t.Currency = "EUR"
			}
			var purpose []string
			for _, d := range e.TxDtls {
				if t.Counterparty == "" {
					if credit {
						t.Counterparty, t.IBAN = d.Dbtr.name(), d.DbtrAcct
					} else {
						t.Counterparty, t.IBAN = d.Cdtr.name(), d.CdtrAcct
					}
				}
				purpose = append(purpose, d.Ustrd...)
			}
			if len(purpose) == 0 && e.AddtlNtryInf != "" {
				purpose = []string{e.AddtlNtryInf}
			}
			t.Purpose = strings.Join(strings.Fields(strings.Join(purpose, " ")), " ")
			t.IBAN = strings.ToUpper(strings.ReplaceAll(t.IBAN, " ", ""))
			if t.BookingDate == "" {
				continue
			}
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, ErrFormat
	}
	return out, nil
}
