# Rechnungsliste

Unter **Rechnungen** stehen alle Rechnungen, Stornorechnungen und Entwürfe – Entwürfe zuerst, danach die neuesten
zuerst.

## Reiter und Filter

- **Reiter** nach Stand: *Alle*, *Entwürfe*, *Offen*, *Überfällig* (offen und Fälligkeit vor heute), *Bezahlt*,
  *Storniert*. Ein Wechsel des Reiters behält Suche und Filter.
- **Suche** in Rechnungsnummer, Kundenname, Kundennummer, Betreff, externer ID (z. B. aus der API oder von Stripe) und
  den Positionstexten; Groß- und Kleinschreibung zählt nicht, `%` und `_` werden wörtlich gesucht.
- **Betrag:** Ein Suchbegriff mit Komma wie `319,00` oder `1.234,56 €` findet zusätzlich Rechnungen mit genau diesem
  Gesamtbetrag (brutto) – auch die zugehörige Stornorechnung über −319,00 €. Zahlen ohne Komma (`2026`, `42`) werden
  nur als Text gesucht, damit Rechnungsnummern und Jahre nicht als Betrag gelten.
- **Kunde**, **Jahr** und **Zeitraum** (*von*/*bis*, jeweils einschließlich) beziehen sich auf das Rechnungsdatum.
  Entwürfe ohne Rechnungsdatum fallen bei Jahr und Zeitraum heraus.
- Alles lässt sich kombinieren; die Filter stehen in der Adresse, die Ansicht lässt sich also als Lesezeichen
  speichern. Ungültige Angaben in der Adresse (z. B. ein falsch geschriebenes Datum) werden ignoriert und oben genannt.
- Die Liste zeigt höchstens 500 Rechnungen; darüber weist sie darauf hin, den Filter einzugrenzen.

## Summe

Die Fußzeile summiert die angezeigten **festgeschriebenen** Rechnungen (brutto, Stornorechnungen negativ) und nennt
den noch **offenen** Betrag der offenen Rechnungen (abzüglich Teilzahlungen). Entwürfe zählen nicht mit, weil sie noch
keine Forderung sind. Die Summe ist eine Übersicht nach Rechnungsdatum – die [EÜR](rechtliches.md)
rechnet dagegen nach Zahlungsdatum.

## CSV-Export

*CSV-Export* liefert die Rechnungen des aktuellen Reiters und Filters (ohne Entwürfe und ohne die Begrenzung auf 500)
mit Nummer, Art (Rechnung, Abschlagsrechnung, Schlussrechnung, Storno), Status, Datum, Fälligkeit, Bezahlt am, Kundennummer, Kunde, Netto, USt, Brutto und der stornierten
Rechnungsnummer. Trennzeichen Semikolon, Dezimalkomma, UTF-8 – passend für eine deutsche Tabellenkalkulation.
Kundennummern und -namen, die mit `=`, `+`, `-` oder `@` beginnen, erhalten ein vorangestelltes `'`, damit die
Tabellenkalkulation sie nicht als Formel ausführt.
