# Schnellsuche

Das Suchfeld oben in der Seitenleiste sucht über alle Bereiche. Die Taste <kbd>/</kbd> springt von jeder Seite
hinein (außer während in ein Feld getippt wird); *Enter* zeigt die Treffer unter **Suche** (`/search`).

## Was gefunden wird

| Bereich | gesucht in |
|---|---|
| Kunden (auch archivierte) | Name, Kundennummer, Ansprechpartner, E-Mail, Ort, USt-IdNr., externe ID; [weitere Ansprechpartner](ansprechpartner.md) (Name, Funktion, E-Mail, Telefon) |
| Lieferanten (auch archivierte) | Name, weitere Schreibweisen, Lieferantennummer, Ansprechpartner, E-Mail, Ort, USt-IdNr., IBAN; weitere Ansprechpartner |
| Rechnungen, Stornos, Entwürfe | Nummer, Kundenname und -nummer, Betreff, externe ID, Positionstexte, Gesamtbetrag |
| Angebote | Nummer, Kundenname und -nummer, Betreff, Positionstexte, Gesamtbetrag |
| Belege (Ausgaben und Einnahmen) | Nummer, Lieferant/Zahler, Beschreibung, externe Belegnummer, Notiz, Bruttobetrag; **Volltext** inkl. Dateiname und Text der angehängten PDF- und XML-Dateien (siehe unten) |
| Bankumsätze | Auftraggeber/Empfänger, IBAN (Leerzeichen egal), Verwendungszweck, Notiz, Betrag |
| Artikel (auch archivierte) | Artikelnummer, Bezeichnung, Positionstext |
| [Projekte](projekte.md) (alle Status) | Name, Kunde, Beschreibung, Titel der Aufgaben |

- Gesucht wird nach „enthält“; Groß- und Kleinschreibung zählt nicht (bei Umlauten schon: `köln` findet „Köln“,
  `ÖL` aber nicht „öl“). `%` und `_` werden wörtlich gesucht.
- **Beträge:** Ein Suchbegriff mit Komma (`319,00`, `1.234,56 €`, `-11,90`) findet zusätzlich Einträge mit genau diesem
  Betrag – unabhängig vom Vorzeichen, also auch die Stornorechnung oder die Abbuchung zum Beleg. Zahlen ohne Komma
  (`2026`, `4711`) werden nur als Text gesucht.
- **Direkt öffnen:** Entspricht der Suchbegriff genau einer Rechnungs-, Angebots-, Beleg-, Kunden-, Lieferanten- oder
  Artikelnummer (z. B. `RE-2026-0042`, Groß/klein egal) und gibt es nur einen solchen Datensatz, öffnet er sich
  sofort.
- Je Bereich erscheinen höchstens 10 Treffer – Rechnungen, Angebote, Belege und Buchungen die neuesten zuerst,
  Kunden, Lieferanten und Artikel nach Name bzw. Nummer, archivierte zuletzt, Projekte aktive zuerst. Gibt es mehr, verweist die Seite bei Kunden, Lieferanten,
  Rechnungen, Artikeln und Projekten auf die vollständige gefilterte Liste (siehe [Rechnungsliste](rechnungen.md)); sonst hilft
  ein genauerer Suchbegriff.
- Der Suchbegriff braucht mindestens 2 und höchstens 200 Zeichen.

Bankumsätze ohne Zuordnung führen zur Liste der offenen Buchungen, zugeordnete zur Rechnung bzw. zum Beleg.

## Volltextsuche in Belegen

Die Schnellsuche und das Suchfeld der **Belegliste** durchsuchen zusätzlich einen Volltextindex des Belegarchivs:
die Angaben des Belegs und den Text seiner Dateien.

- **Was gelesen wird:** die Textebene von PDF-Dateien (höchstens 100 Seiten, 200 000 Zeichen je Datei) und der Inhalt
  von XML-Dateien (E-Rechnungen). **Fotos und eingescannte PDFs ohne Textebene** enthalten keinen lesbaren Text –
  eine Texterkennung (OCR) gibt es nicht; dort hilft eine aussagekräftige Beschreibung am Beleg.
- **Wie gesucht wird:** Jedes Wort des Suchbegriffs muss vorkommen, als Wortanfang (`heizung` findet
  „Heizungsanlage“, `druckerpat 88123` findet einen Beleg, in dem beides steht). Groß-/Kleinschreibung und Akzente
  zählen nicht (`buro` findet „Büro“); `ß` und `ss` sind verschieden. Satzzeichen trennen Wörter.
- Die **Fundstelle** steht unter dem Treffer, das gefundene Wort in »…«.
- Der Text wird beim Hochladen gelesen und mit dem Beleg in der Datenbank gespeichert (auch in der Sicherung).
  Belegdateien aus der Zeit vor dieser Funktion oder aus einer eingespielten älteren Sicherung liest Billbird nach dem
  Start bzw. nach dem Einspielen im Hintergrund nach; das Protokoll meldet `volltext: belegdateien gelesen`.
