package bank

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// FuzzParse liest beliebige Dateien als Kontoauszug. Gezielt fuzzen mit
//
//	go test -run=^$ -fuzz=FuzzParse -fuzztime=2m ./internal/bank/
//
// Geprüft wird: kein Absturz; entweder ein Fehler oder mindestens eine Buchung; jede Buchung hat ein gültiges
// Datum, eine Währung und einen eindeutigen Schlüssel der richtigen Quelle; ein zweites Einlesen liefert genau
// dieselben Schlüssel (sonst würde ein erneuter Import doppelt buchen).
func FuzzParse(f *testing.F) {
	for _, s := range [][]byte{
		postbankCSV,
		[]byte("Buchungsdatum;Empf\xe4nger;Verwendungszweck;Soll;Haben\n01.12.26;M\xfcller;Abo;;12,50\n02.12.26;X;Y;5,00;\n"),
		[]byte("Buchungstag,Betrag,Verwendungszweck,Name\n2026-01-02,12.50,Test,A\n2026-01-03,-1.00,Test,B\n"),
		[]byte("Buchungstag\tBetrag\tVerwendungszweck\n02.01.2026\t1.000\t\n"),
		[]byte("\xef\xbb\xbfDatum;Betrag (€);Beschreibung;IBAN\n31.12.2026;-2.000;Miete;DE02 1203 0000 0000 2020 51\n"),
		[]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.08"><BkToCstmrStmt><Stmt>
<Ntry><Amt Ccy="EUR">59.50</Amt><CdtDbtInd>CRDT</CdtDbtInd><BookgDt><Dt>2026-12-01</Dt></BookgDt><ValDt><Dt>2026-12-01</Dt></ValDt>
<NtryDtls><TxDtls><RltdPties><Dbtr><Pty><Nm>Beispiel AG</Nm></Pty></Dbtr><DbtrAcct><Id><IBAN>DE44500105175407324931</IBAN></Id></DbtrAcct></RltdPties>
<RmtInf><Ustrd>RE-2026-0001</Ustrd></RmtInf></TxDtls></NtryDtls></Ntry>
<Ntry><Amt Ccy="EUR">10.00</Amt><CdtDbtInd>DBIT</CdtDbtInd><BookgDt><DtTm>2026-12-02T10:00:00</DtTm></BookgDt><AddtlNtryInf>Gebühr</AddtlNtryInf></Ntry>
</Stmt></BkToCstmrStmt></Document>`),
		[]byte(`<Document><BkToCstmrAcctRpt><Rpt><Ntry><Amt>1</Amt><BookgDt><Dt>2026-02-29</Dt></BookgDt></Ntry></Rpt></BkToCstmrAcctRpt></Document>`),
		[]byte(""), []byte("<"), []byte(";;;\n"),
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		txs, err := Parse(data)
		if err != nil {
			if txs != nil {
				t.Fatalf("Fehler %v, aber %d Buchungen", err, len(txs))
			}
			return
		}
		if len(txs) == 0 {
			t.Fatal("kein Fehler, aber keine Buchungen")
		}
		source := "csv"
		if bytes.HasPrefix(bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))), []byte("<")) {
			source = "camt"
		}
		keys := map[string]bool{}
		for i, tx := range txs {
			if !validDate(tx.BookingDate) {
				t.Errorf("Buchung %d: Buchungstag %q ist kein Datum", i, tx.BookingDate)
			}
			if tx.ValueDate != "" && !validDate(tx.ValueDate) {
				t.Errorf("Buchung %d: Wertstellung %q ist kein Datum", i, tx.ValueDate)
			}
			if tx.Currency == "" || tx.Currency != strings.ToUpper(tx.Currency) {
				t.Errorf("Buchung %d: Währung %q", i, tx.Currency)
			}
			if strings.ContainsAny(tx.IBAN, " ") || tx.IBAN != strings.ToUpper(tx.IBAN) {
				t.Errorf("Buchung %d: IBAN %q nicht normalisiert", i, tx.IBAN)
			}
			if tx.Purpose != strings.Join(strings.Fields(tx.Purpose), " ") {
				t.Errorf("Buchung %d: Verwendungszweck %q nicht zusammengefasst", i, tx.Purpose)
			}
			for _, s := range []string{tx.Counterparty, tx.Purpose, tx.IBAN} {
				if !utf8.ValidString(s) {
					t.Errorf("Buchung %d: kein gültiges UTF-8: %q", i, s)
				}
			}
			if tx.Key == "" || keys[tx.Key] {
				t.Errorf("Buchung %d: Schlüssel %q leer oder doppelt", i, tx.Key)
			}
			keys[tx.Key] = true
			if got := KeySource(tx.Key); got != source {
				t.Errorf("Buchung %d: Schlüssel %q gehört zu %q, erwartet %q", i, tx.Key, got, source)
			}
		}
		again, err := Parse(data)
		if err != nil || len(again) != len(txs) {
			t.Fatalf("zweites Einlesen: %d Buchungen, %v", len(again), err)
		}
		for i := range txs {
			if again[i] != txs[i] {
				t.Errorf("zweites Einlesen weicht ab: %+v ≠ %+v", again[i], txs[i])
			}
		}
	})
}

func validDate(s string) bool {
	d, err := time.Parse("2006-01-02", s)
	return err == nil && d.Format("2006-01-02") == s
}
