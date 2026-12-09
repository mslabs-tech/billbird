package bank

import (
	"strings"
	"testing"
)

// Aufbau wie der Umsatz-Export im Postbank/FYRST-Online-Banking (Kopfzeilen,
// Semikolon, Latin-1). Die echten Spaltennamen können abweichen: die Spalten
// werden am Namen erkannt.
var postbankCSV = []byte("Umsätze Geschäftskonto;;;\n" +
	"Zeitraum: 01.11.2026 - 30.11.2026;;;\n" +
	"\n" +
	"Buchungstag;Wert;Umsatzart;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;BIC;Kundenreferenz;Mandatsreferenz;Gläubiger ID;Fremde Gebühren;Betrag;Abweichender Empfänger;Anzahl der Aufträge;Anzahl der Schecks;Soll;Haben;Währung\n" +
	"03.11.2026;03.11.2026;Gutschrift;Muster GmbH;RE-2026-0001 Danke;DE02120300000000202051;BYLADEM1001;;;;;1.190,00;;;;;1.190,00;EUR\n" +
	"04.11.2026;04.11.2026;Lastschrift;Hosting AG;Server November;DE89370400440532013000;COBADEFFXXX;;;;;-29,99;;;;-29,99;;EUR\n" +
	"04.11.2026;04.11.2026;Lastschrift;Hosting AG;Server November;DE89370400440532013000;COBADEFFXXX;;;;;-29,99;;;;-29,99;;EUR\n" +
	";;;;;;;;;;;Kontostand;1.130,02;;;;;\n")

func TestParseCSV(t *testing.T) {
	txs, err := Parse(postbankCSV)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 3 {
		t.Fatalf("%d Buchungen: %+v", len(txs), txs)
	}
	a := txs[0]
	if a.BookingDate != "2026-11-03" || a.AmountCents != 119000 || a.Counterparty != "Muster GmbH" ||
		a.IBAN != "DE02120300000000202051" || a.Purpose != "RE-2026-0001 Danke" {
		t.Fatalf("%+v", a)
	}
	if txs[1].AmountCents != -2999 {
		t.Fatal(txs[1].AmountCents)
	}
	if txs[1].Key == txs[2].Key {
		t.Fatal("gleiche Buchungen brauchen unterschiedliche Schlüssel")
	}
	again, _ := Parse(postbankCSV)
	if again[2].Key != txs[2].Key {
		t.Fatal("Schlüssel müssen stabil sein")
	}
}

func TestParseCSVLatin1SollHaben(t *testing.T) {
	data := []byte("Buchungsdatum;Empf\xe4nger;Verwendungszweck;Soll;Haben\n01.12.26;M\xfcller;Abo;;12,50\n02.12.26;X;Y;5,00;\n")
	txs, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 2 || txs[0].Counterparty != "Müller" || txs[0].AmountCents != 1250 || txs[1].AmountCents != -500 {
		t.Fatalf("%+v", txs)
	}
}

func TestParseCAMT(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.08"><BkToCstmrStmt><Stmt>
<Ntry><Amt Ccy="EUR">59.50</Amt><CdtDbtInd>CRDT</CdtDbtInd><BookgDt><Dt>2026-12-01</Dt></BookgDt><ValDt><Dt>2026-12-01</Dt></ValDt>
<NtryDtls><TxDtls><RltdPties><Dbtr><Pty><Nm>Beispiel AG</Nm></Pty></Dbtr><DbtrAcct><Id><IBAN>DE44500105175407324931</IBAN></Id></DbtrAcct></RltdPties>
<RmtInf><Ustrd>Werbung Dezember</Ustrd><Ustrd>Kd 4711</Ustrd></RmtInf></TxDtls></NtryDtls></Ntry>
<Ntry><Amt Ccy="EUR">10.00</Amt><CdtDbtInd>DBIT</CdtDbtInd><BookgDt><Dt>2026-12-02</Dt></BookgDt></Ntry>
</Stmt></BkToCstmrStmt></Document>`)
	txs, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 2 || txs[0].AmountCents != 5950 || txs[0].Counterparty != "Beispiel AG" ||
		txs[0].Purpose != "Werbung Dezember Kd 4711" || txs[1].AmountCents != -1000 {
		t.Fatalf("%+v", txs)
	}
}

// Aufbau wie der echte FYRST-Export (UTF-8 mit BOM, Vorspann, einstellige Tage,
// eine Nachkommastelle, Kontostand am Ende). Alle Werte sind erfunden.
var fyrstCSV = []byte("\xef\xbb\xbfUmsätze\n" +
	"Konto;Filial-/Kontonummer;IBAN;Währung\n" +
	"FYRST Base;211 0000000 00;DE00100100100000000000;EUR\n" +
	"\n" +
	"1.1.2026 - 07.12.2026\n" +
	"Aktueller Kontostand;;;;1.234,56;EUR\n" +
	"Hinweis: Die Umsätze werden nicht abschließend dargestellt.\n" +
	"Buchungstag;Wert;Umsatzart;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;BIC;Kundenreferenz;Mandatsreferenz;Gläubiger ID;Fremde Gebühren;Betrag;Abweichender Empfänger;Anzahl der Aufträge;Anzahl der Schecks;Soll;Haben;Währung\n" +
	"2.10.2026;2.10.2026;SEPA Gutschrift;Beispiel Kunde GmbH;RE-2026-0007;DE02120300000000202051;;NOTPROVIDED;;;;50,5;;;;;50,5;EUR\n" +
	"15.11.2026;15.11.2026;SEPA Lastschrift;Hosting AG;Rechnung 4711//Berlin;DE89370400440532013000;;KREF123;MREF1;DE98ZZZ09999999999;;-12,99;;;;-12,99;;EUR\n" +
	"Kontostand;07.12.2026;;;1.234,56;EUR\n")

func TestParseFYRST(t *testing.T) {
	txs, err := Parse(fyrstCSV)
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 2 || txs[0].BookingDate != "2026-10-02" || txs[0].AmountCents != 5050 || txs[0].Counterparty != "Beispiel Kunde GmbH" ||
		txs[1].AmountCents != -1299 || txs[1].Purpose != "Rechnung 4711//Berlin" {
		t.Fatalf("%+v", txs)
	}
}

// FYRST lässt bei runden Beträgen ",00" weg: "-2.000" sind -2000 €, nicht -2 €.
func TestParseFYRSTRoundAmounts(t *testing.T) {
	csv := []byte("Umsätze\n" +
		"Buchungstag;Wert;Umsatzart;Begünstigter / Auftraggeber;Verwendungszweck;IBAN / Kontonummer;BIC;Kundenreferenz;Mandatsreferenz;Gläubiger ID;Fremde Gebühren;Betrag;Abweichender Empfänger;Anzahl der Aufträge;Anzahl der Schecks;Soll;Haben;Währung\n" +
		"24.6.2026;24.6.2026;Überweisung;Vermieter;Miete;DE89370400440532013000;;;;;;-2.000;;;;-2.000;;EUR\n" +
		"25.6.2026;25.6.2026;Gutschrift;Kunde;RE-1;DE02120300000000202051;;;;;;99;;;;;99;EUR\n" +
		"26.6.2026;26.6.2026;Gutschrift;Kunde;RE-2;DE02120300000000202051;;;;;;1.500,5;;;;;1.500,5;EUR\n" +
		"27.6.2026;27.6.2026;Lastschrift;Shop;Bestellung;;;;;;;-12.345,67;;;;-12.345,67;;EUR\n")
	txs, err := Parse(csv)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{-200000, 9900, 150050, -1234567}
	if len(txs) != len(want) {
		t.Fatalf("%d Buchungen", len(txs))
	}
	for i, w := range want {
		if txs[i].AmountCents != w {
			t.Errorf("Buchung %d: %d Cent, erwartet %d", i, txs[i].AmountCents, w)
		}
	}
}

// Datei ohne Komma in den Beträgen: Punkt ist Dezimaltrenner; Mehrdeutiges bricht ab.
func TestParseCSVDecimalPoint(t *testing.T) {
	txs, err := Parse([]byte("Buchungstag;Betrag;Verwendungszweck\n2026-01-02;-12.5;A\n2026-01-03;1234.56;B\n"))
	if err != nil || len(txs) != 2 || txs[0].AmountCents != -1250 || txs[1].AmountCents != 123456 {
		t.Fatalf("%+v %v", txs, err)
	}
	if _, err := Parse([]byte("Buchungstag;Betrag;Verwendungszweck\n2026-01-02;-2.000;A\n")); err == nil {
		t.Fatal("mehrdeutiger Betrag ohne Kommas in der Datei muss abbrechen")
	}
}

// Ein unlesbarer Betrag darf nie zu einer stillschweigend fehlenden Buchung führen.
func TestParseCSVBadAmountFails(t *testing.T) {
	_, err := Parse([]byte("Buchungstag;Betrag;Verwendungszweck\n02.01.2026;12,50;A\n03.01.2026;zwölf;B\n"))
	if err == nil || !strings.Contains(err.Error(), "zwölf") {
		t.Fatalf("Fehler erwartet, bekommen: %v", err)
	}
	camt := []byte(`<?xml version="1.0"?><Document><BkToCstmrStmt><Stmt><Ntry><Amt Ccy="EUR">12,50</Amt><CdtDbtInd>DBIT</CdtDbtInd><BookgDt><Dt>2026-01-02</Dt></BookgDt></Ntry></Stmt></BkToCstmrStmt></Document>`)
	if _, err := ParseCAMT(camt); err == nil {
		t.Fatal("CAMT mit unlesbarem Betrag muss abbrechen")
	}
}

// Ein ungültiges Datum in CAMT darf nicht ungeprüft gespeichert werden (gefunden mit FuzzParse): Es würde in
// keinem Jahr der EÜR auftauchen. Wie beim Betrag bricht der Import ab, statt die Buchung wegzulassen.
func TestParseCAMTBadDateFails(t *testing.T) {
	entry := func(book, val string) []byte {
		return []byte(`<?xml version="1.0"?><Document><BkToCstmrStmt><Stmt><Ntry><Amt Ccy="EUR">12.50</Amt><CdtDbtInd>CRDT</CdtDbtInd>` +
			`<BookgDt>` + book + `</BookgDt><ValDt>` + val + `</ValDt></Ntry></Stmt></BkToCstmrStmt></Document>`)
	}
	for _, c := range []struct{ book, val string }{
		{"<Dt>2026-02-29</Dt>", ""},              // kein Schaltjahr
		{"<Dt>2026-13-01</Dt>", ""},              // Monat 13
		{"<Dt>gestern</Dt>", ""},                 // kein Datum
		{"<DtTm>2026-04-31T10:00:00</DtTm>", ""}, // 31. April
		{"<Dt>2026-01-02</Dt>", "<Dt>2026-02-30</Dt>"},
	} {
		if txs, err := ParseCAMT(entry(c.book, c.val)); err == nil {
			t.Errorf("%s / %s: Fehler erwartet, bekommen %+v", c.book, c.val, txs)
		}
	}
	// gültig: Schalttag 2028, Datum mit Uhrzeit und Leerraum um das Datum
	txs, err := ParseCAMT(entry("<Dt> 2028-02-29 </Dt>", "<DtTm>2028-03-01T00:00:00+01:00</DtTm>"))
	if err != nil || len(txs) != 1 || txs[0].BookingDate != "2028-02-29" || txs[0].ValueDate != "2028-03-01" {
		t.Fatalf("%+v, %v", txs, err)
	}
}
