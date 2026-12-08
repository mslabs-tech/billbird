# Datenexport für die Betriebsprüfung

> Hilfe, keine Steuerberatung. Welche Daten das Finanzamt anfordert, legt die Prüferin bzw. der Prüfer fest.

Bei einer Außenprüfung darf das Finanzamt die steuerlich relevanten Daten auf einem Datenträger verlangen
(Datenträgerüberlassung, § 147 Abs. 6 AO, GoBD Rz. 165 ff.). Billbird erzeugt dafür je Kalenderjahr ein ZIP, das
Prüfprogramme direkt einlesen können.

## Export herunterladen

*Einstellungen → Buchhaltung → Datenexport für die Betriebsprüfung* (Adresse `/gobd`): Jahr wählen,
**Export herunterladen**. Vorausgewählt ist das Vorjahr. Die Datei heißt `gobd-export-JJJJ.zip`; jeder Export steht
im Änderungsprotokoll („datenexport betriebsprüfung“ mit dem Jahr).

## Inhalt

| Datei | Inhalt |
|---|---|
| `index.xml` | Beschreibung aller Tabellen nach dem Beschreibungsstandard für die Datenträgerüberlassung |
| `gdpdu-01-09-2004.dtd` | die zugehörige DTD (muss im selben Verzeichnis wie `index.xml` liegen) |
| `rechnungen.csv` | festgeschriebene Rechnungen und Stornorechnungen mit Rechnungsdatum **oder** einer Zahlung bzw. einem Abzug im Jahr – eine Rechnung vom Dezember, die im Januar bezahlt wird, steht also in beiden Jahren |
| `rechnungspositionen.csv` | die Positionen dieser Rechnungen (Menge, Einheit, Einzelpreis, Steuersatz, Rabatt, Netto) |
| `zahlungen.csv` | Zahlungseingänge und Erstattungen mit Datum im Jahr, aufgeteilt in Netto und Umsatzsteuer |
| `abzuege.csv` | [Skonto](skonto.md) und [Forderungsausfall](forderungsausfall.md) mit Datum im Jahr |
| `belege.csv` | Ausgaben und sonstige Einnahmen mit Belegdatum, Zahlungsdatum oder abweichendem EÜR-Jahr im Jahr |
| `bankumsaetze.csv` | Kontoumsätze mit Buchungsdatum im Jahr und ihre Zuordnung zu Rechnung oder Beleg |
| `kunden.csv`, `lieferanten.csv` | Stammdaten im aktuellen Stand |
| `kategorien.csv` | eigene Kategorien und ihre Position in der Einnahmenüberschussrechnung |

Entwürfe fehlen bewusst – sie sind noch kein Beleg. Rechnungs-PDFs, E-Rechnungen und Belegdateien gehören nicht zu
den Tabellen; sie liegen in der [Datensicherung](datensicherung.md) und lassen sich in Billbird einzeln herunterladen.

Verknüpfungen stehen in `index.xml` als Schlüssel: Positionen, Zahlungen und Abzüge verweisen über die
**Rechnungs-ID** auf `rechnungen.csv`. Die Zahlungen nennen außerdem die Bankumsatz-ID, die Bankumsätze die
Rechnungs- bzw. Belegnummer.

## Format der Tabellen

- UTF-8, Semikolon als Spaltentrenner, Zeilenende CR LF; die erste Zeile enthält die Spaltennamen
  (in `index.xml` über `<Range><From>2</From></Range>` übersprungen).
- Text steht in doppelten Anführungszeichen, innere Anführungszeichen sind verdoppelt; Zeilenumbrüche im Text
  bleiben als einzelnes LF erhalten.
- Beträge in Euro mit Dezimalkomma und zwei Nachkommastellen, ohne Tausendertrenner, negativ mit vorangestelltem
  Minus (z. B. Stornorechnungen). Mengen mit drei, Steuersätze und Rabatte in Prozent mit zwei Nachkommastellen.
- Datum als `TT.MM.JJJJ`; ein leeres Feld heißt „nicht gesetzt“.

## Fehlersuche

- **„Export nicht möglich: Jahr ungültig“**: Das Jahr muss vierstellig sein (z. B. `2026`).
- **Ein Jahr fehlt in der Auswahl**: Angeboten werden die Jahre ab der ältesten Rechnung, dem ältesten Beleg bzw.
  Bankumsatz bis heute. Ein Export für ein anderes Jahr geht über `/gobd/export?jahr=JJJJ`.
