# Artikelstamm

Unter *Artikel* legst du Leistungen und Produkte an, die du immer wieder berechnest – mit Text, Einheit, Preis und
Steuersatz. In Rechnungen, Angeboten und wiederkehrenden Rechnungen fügst du sie über **„Artikel einfügen“** über
der Positionstabelle ein.

## Felder

| Feld | Bedeutung |
|---|---|
| Bezeichnung * | Kurzname für Auswahl und Liste |
| Artikelnummer | optional, muss eindeutig sein |
| Einheit | z. B. Std., Monat, Stück, pauschal |
| Positionstext | so erscheint die Position im Dokument (mehrzeilig möglich); leer = Bezeichnung |
| Einzelpreis | in Euro, höchstens zwei Nachkommastellen, 0 bis 10 Mio. € |
| Steuersatz | Standard aus den Einstellungen; bei Kleinunternehmern ausgeblendet |
| Bruttopreis | Preis enthält die Umsatzsteuer (bei Kleinunternehmern immer: der Preis ist der Endpreis) |
| archiviert | nicht mehr in der Auswahl, bleibt aber in der Liste (*archivierte zeigen*) |

## Einfügen

Die Auswahl kopiert Positionstext, Einheit, Preis und Steuersatz in die erste leere Positionszeile (sonst in eine
neue), Menge 1; danach steht der Cursor in der Menge. Alles bleibt im Dokument änderbar.

Hat das Dokument eine andere Preisart als der Artikel, wird der Preis mit dem Steuersatz des Artikels umgerechnet
und kaufmännisch auf Cent gerundet:

| Artikel | Dokument | Rechnung | Beispiel |
|---|---|---|---|
| netto | Bruttopreise | Preis × (100 % + Satz) | 99,99 € netto, 19 % → 118,99 € |
| brutto | Nettopreise | Preis ÷ (100 % + Satz) | 10,00 € brutto, 7 % → 9,35 € |

Bei Kleinunternehmern wird nie umgerechnet.

**Kopie, kein Verweis:** Dokumente enthalten nur die kopierten Werte. Ändern, archivieren oder löschen eines
Artikels wirkt nie auf bestehende Rechnungen, Angebote oder Vorlagen – das ist auch für die Unveränderbarkeit
festgeschriebener Rechnungen (GoBD) wichtig. Wer Preise erhöht, passt wiederkehrende Rechnungen deshalb selbst an.

## CSV-Export und -Import

Unter *Artikel → CSV-Import und -Export*. Der Export enthält alle Artikel (auch archivierte) mit den Spalten
`Artikelnummer`, `Bezeichnung`, `Positionstext`, `Einheit`, `Preis` (deutsch, z. B. `1.234,50`), `Preisart`
(`netto`/`brutto`), `Steuersatz (%)` und `Archiviert` (`ja` oder leer). Semikolon, UTF-8 mit BOM; Inhalte, die eine
Tabellenkalkulation als Formel lesen würde, beginnen mit `'`.

Der Import liest diese Datei unverändert wieder ein, aber auch Dateien aus anderen Programmen:

- **Trennzeichen** Semikolon, Komma oder Tab; **Zeichensatz** UTF-8 oder Windows-1252.
- **Spalten** werden am Namen erkannt (Groß/klein, Leer- und Satzzeichen egal), z. B. *Artikelnr*, *SKU*,
  *Artikelname*, *Beschreibung*, *ME*, *Einzelpreis*, *VK-Preis*, *MwSt*. Pflicht ist eine Spalte *Bezeichnung*
  (oder *Name*, *Artikel*) und ein Preis je Zeile. Nicht erkannte Spalten werden genannt und ignoriert.
- **Preisart:** Spalte *Preisart* (`netto` oder `brutto`, leer = netto). Ohne sie entscheiden die Spalten
  *Preis netto* bzw. *Preis brutto*; stehen beide da, gilt der Nettopreis.
- **Steuersatz** in Prozent (`19`, `19 %`, `7,5`), leer = Standard aus den Einstellungen. Bei Kleinunternehmern
  wird er ignoriert und der Preis gilt als Endpreis – wie im Formular.
- **Dubletten** werden übersprungen und genannt: gleiche Artikelnummer bzw. – ohne Nummer – gleiche Bezeichnung
  eines Artikels ohne Nummer (Groß/klein egal), auch innerhalb der Datei. Vorhandene Artikel werden nie geändert.
- **Alles oder nichts:** Enthält eine Zeile einen Fehler (z. B. Preis fehlt, mehr als zwei Nachkommastellen,
  ungültiger Steuersatz), wird nichts importiert; die Meldung nennt die Zeilen (höchstens 20).
- Höchstens 2 MB und 5.000 Zeilen je Datei.
