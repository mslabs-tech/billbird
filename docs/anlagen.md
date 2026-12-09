# Anlagegüter und Abschreibung (AfA)

Was länger als ein Jahr im Betrieb genutzt wird und mehr als 800 € netto kostet (z. B. Möbel, Maschinen, Fahrzeuge,
teure Rechner), zählt in der EÜR nicht beim Kauf als Ausgabe. Die Kosten werden über die Nutzungsdauer verteilt
(Absetzung für Abnutzung, § 7 EStG). Billbird rechnet das aus und führt das Anlageverzeichnis, das zur EÜR gehört
(§ 4 Abs. 3 Satz 5 EStG).

> Steuerliche Hinweise in Billbird und hier sind eine Hilfe, keine Steuerberatung.

## Erfassen

Lege unter *Belege → Ausgabe erfassen* einen Beleg in einer Kategorie der Position **Anlagegüter** an (Standard:
„Anlagegüter (Abschreibung)“; eigene Kategorien unter *Einstellungen → Buchhaltung → Kategorien verwalten* möglich). Darunter erscheinen die
Angaben zur Abschreibung:

| Feld | Bedeutung |
|---|---|
| Abschreibung | **linear** über die Nutzungsdauer oder **Sammelposten** (nur über 250 € bis 1.000 €) |
| Nutzungsdauer | in ganzen Jahren, laut amtlicher AfA-Tabelle (z. B. Büromöbel 13, Pkw 6). Für Computerhardware und Software ist nach dem BMF-Schreiben vom 22.02.2022 ein Jahr möglich. |
| Angeschafft am | Tag der Lieferung bzw. Übergabe; leer = Belegdatum |
| Abgang am | bei Verkauf, Entnahme oder Verschrottung |

Ohne Nutzungsdauer wird keine AfA gerechnet; das Anlagegut steht dann in der Prüfliste der EÜR und im
Anlageverzeichnis unter „Bitte prüfen“. Am Beleg zeigt Billbird den kompletten Abschreibungsplan.

## So wird gerechnet

- **Anschaffungskosten** sind der Nettobetrag; die Vorsteuer wird wie bei jeder Ausgabe bei Zahlung abgezogen.
  Als Kleinunternehmer gibt es keinen Vorsteuerabzug, dann ist der Bruttobetrag die Grundlage. Maßgeblich ist der
  Status am Tag der Anschaffung – ein späterer Wechsel ändert die Abschreibung nicht
  ([Wechsel mit Datum](rechtliches.md#kleinunternehmer--19-ustg)).
- **Maßgeblich ist die Anschaffung, nicht die Zahlung.** Ein im Dezember geliefertes und im Januar bezahltes Gerät
  wird ab Dezember abgeschrieben.
- **Linear, monatsgenau** (§ 7 Abs. 1 EStG): Im Anschaffungsjahr zählen die Monate ab dem Anschaffungsmonat
  (Lieferung am 15.07. → Juli bis Dezember = 6 Monate). Billbird rechnet in Cent über die ganze Laufzeit: Bis Ende
  jedes Jahres sind *Kosten × abgelaufene Monate ÷ alle Monate* (kaufmännisch gerundet) abgeschrieben, die
  Jahres-AfA ist die Differenz zum Vorjahr. Alle Jahre zusammen ergeben so genau die Anschaffungskosten.
  Beispiel: 2.000 € über 3 Jahre ab Juli 2026 → 333,33 € (2026), 666,67 €, 666,67 €, 333,33 € (2029).
  Das gilt auch bei einem Jahr Nutzungsdauer: Ein im September gekaufter Rechner wird zu 4/12 im Kaufjahr und zu
  8/12 im Folgejahr abgeschrieben, so wie es § 7 Abs. 1 Satz 4 EStG vorsieht.
- **Sammelposten** (§ 6 Abs. 2a EStG): Güter über 250 € bis 1.000 € netto werden im Anschaffungsjahr und in den vier
  Folgejahren mit je einem Fünftel abgeschrieben, unabhängig vom Monat. Ein Abgang ändert daran nichts.
- **Abgang:** Die lineare AfA läuft bis einschließlich des Abgangsmonats; der verbleibende Buchwert
  (Restbuchwert) ist im Abgangsjahr Betriebsausgabe. Einen Verkaufserlös erfasst du als sonstige Einnahme.

## Geringwertige Wirtschaftsgüter und Sammelposten

- Bis 800 € netto kannst du ein Wirtschaftsgut sofort als Ausgabe abziehen (Kategorie „Geringwertige
  Wirtschaftsgüter“; § 6 Abs. 2 EStG). Es zählt dann wie jede Ausgabe bei Zahlung.
- Der Sammelposten ist ein Wahlrecht, das für alle Güter über 250 € bis 1.000 € eines Jahres **einheitlich** gilt.
  Wer ihn nutzt, darf nur Güter bis 250 € sofort abziehen. Billbird weist im Anlageverzeichnis und in der EÜR darauf hin,
  wenn in einem Jahr beides gemischt ist oder ein GWG über 800 € gebucht wurde.
- Für sofort abgezogene Güter über 250 € verlangt § 6 Abs. 2 EStG Tag der Anschaffung und Kosten in einem
  Verzeichnis, sofern sie nicht aus der Buchführung ersichtlich sind – der Beleg mit Datum und Beschreibung in der
  Kategorie „Geringwertige Wirtschaftsgüter“ enthält diese Angaben.

## Anlageverzeichnis

*EÜR → Anlageverzeichnis* (`/reports/anlagen`) zeigt für ein Jahr jedes Anlagegut mit Anschaffung, Kosten, Art der
Abschreibung, Buchwert am 1.1. bzw. Zugang, AfA, Abgang mit Restbuchwert und Buchwert am 31.12., darunter die Summen;
als CSV herunterladbar. In der EÜR stehen die Summen als eigene Positionen:

| EÜR-Position | Inhalt |
|---|---|
| Absetzung für Abnutzung (AfA) auf Anlagegüter | lineare AfA des Jahres |
| Auflösung Sammelposten (§ 6 Abs. 2a EStG) | je ein Fünftel der Sammelposten |
| Restbuchwert ausgeschiedener Anlagegüter | Buchwert der im Jahr abgegangenen Güter |

## Noch nicht unterstützt

- Degressive AfA (für bewegliche Güter, die vom 01.07.2025 bis 31.12.2027 angeschafft werden, möglich) und
  Sonderabschreibungen (§ 7g EStG): bitte gesondert mit dem Steuerberater berechnen.
- Gebäude, Einlagen aus dem Privatvermögen und nachträgliche Anschaffungskosten.
