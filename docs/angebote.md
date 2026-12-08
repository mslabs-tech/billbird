# Angebote

Unter *Angebote* schreibst du Angebote im selben Briefformat wie Rechnungen, stellst sie mit eigener Nummer aus,
verschickst sie per E-Mail und machst aus einem angenommenen Angebot mit einem Klick einen Rechnungsentwurf.

Ein Angebot ist **keine Rechnung**: Es zählt weder in der EÜR noch in der Umsatzsteuer, bei offenen Posten oder in
den Auswertungen. Erst die daraus erstellte und festgeschriebene Rechnung zählt.

## Ablauf

| Status | Bedeutung |
|---|---|
| Entwurf | frei änderbar, PDF-Vorschau mit „ENTWURF“, löschbar |
| offen | ausgestellt: Nummer vergeben, PDF gespeichert, **unveränderlich** |
| abgelaufen | offen und „Gültig bis“ ist vorbei (nur Anzeige; lässt sich trotzdem noch annehmen und berechnen) |
| angenommen / abgelehnt | von Hand gesetzt, lässt sich wieder auf „offen“ zurückstellen |
| berechnet | aus dem Angebot wurde eine Rechnung erstellt |

1. **Anlegen:** *Angebote → Neues Angebot* oder auf der Kundenseite *Angebot schreiben*. Kunde, Angebotsdatum,
   Gültigkeit, optional Leistungsdatum bzw. -zeitraum, Betreff, Kategorie, Texte und Positionen wie bei der
   Rechnung (auch Bruttopreise; als Kleinunternehmer ohne Umsatzsteuer und mit Hinweis auf § 19 UStG).
2. **Ausstellen:** *Speichern & ausstellen* bzw. auf der Entwurfsseite. Dabei wird die nächste Angebotsnummer
   vergeben (eigener Nummernkreis, je Jahr neu), leeres Datum = heute, leere Gültigkeit = Datum + Gültigkeitsdauer
   aus den Einstellungen, und das PDF einmal erzeugt (PDF/A-3b, ohne E-Rechnung). Danach lässt sich das Angebot
   nicht mehr ändern oder löschen; für eine geänderte Fassung *Als neuen Entwurf kopieren*.
3. **Versenden:** auf der Angebotsseite per E-Mail mit dem PDF im Anhang (Versandzeitpunkt wird vermerkt) oder
   PDF herunterladen.
4. **Entscheidung:** *Angenommen* oder *Abgelehnt*.
5. **In Rechnung umwandeln** (offen oder angenommen): legt einen **Rechnungsentwurf** an mit Kunde (aktuelle
   Kundendaten), Betreff, Leistungsdatum, Positionen, Preisart und Kategorie; Einleitung und Schlusstext kommen aus
   den Rechnungsvorlagen. Den Entwurf prüfen (z. B. tatsächliches Leistungsdatum, Mengen) und festschreiben. Die
   Rechnung verweist auf das Angebot und umgekehrt. Wird der Rechnungsentwurf gelöscht, ist das Angebot wieder
   „angenommen“ und kann erneut umgewandelt werden.

Vor der Rechnung lassen sich **Abschlagsrechnungen** über einen Prozentsatz des Angebots erstellen; die Rechnung aus
dem Angebot wird dann zur **Schlussrechnung**, die die Abschläge abzieht – siehe
[Abschlags- und Schlussrechnungen](abschlagsrechnungen.md).

Hat sich die Kleinunternehmer-Einstellung seit dem Anlegen eines Entwurfs geändert, muss er vor dem Ausstellen
einmal geöffnet und gespeichert werden (wie bei Rechnungen), damit der Steuerausweis stimmt.

## Übersicht und Export

Die Liste hat Reiter nach Status (inkl. „Abgelaufen“) und zeigt die Summe. *CSV-Export* liefert die Angebote des
gewählten Reiters mit Nummer, Datum, Gültigkeit, Kunde, Betreff, Netto, USt, Brutto, Status und Rechnungsnummer
(Semikolon-getrennt, UTF-8). Texte, die mit `=`, `+`, `-` oder `@` beginnen, erhalten ein vorangestelltes `'`, damit
Tabellenprogramme sie nicht als Formel ausführen.

## Einstellungen

Unter *Einstellungen → Angebote*:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Präfix Angebotsnummer | `AN-{JJJJ}-` | `{JJJJ}` = Jahr; muss sich vom Rechnungspräfix unterscheiden; leer = Standard |
| Gültigkeit (Tage) | 30 | Vorgabe für „Gültig bis“, 1–365; leer = Standard |
| Einleitung, Schlusstext | Mustertext | Vorgabe für neue Angebote |
| E-Mail-Betreff, E-Mail-Text | Mustertext | Vorlage für den Versand |

Die Anzahl der Stellen der laufenden Nummer gilt für Rechnungen und Angebote gemeinsam.

Platzhalter in Schlusstext und E-Mail: `{nummer}`, `{datum}`, `{betrag}` (Gesamtbetrag), `{gueltig}`; in der E-Mail
zusätzlich `{firma}`, `{kunde}`, `{ansprechpartner}`.

## Aufbewahrung (Hilfe, keine Rechtsberatung)

Abgesandte Angebote sind Geschäftsbriefe; wenn daraus ein Auftrag wird, sind sie 6 Jahre aufzubewahren (siehe
[Rechtliches](rechtliches.md#aufbewahrungsfristen)). Ausgestellte Angebote liegen deshalb unveränderlich in der
Datenbank und damit im Backup.

## Fehlersuche

| Meldung | Ursache |
|---|---|
| „Gültig bis“ liegt vor dem Angebotsdatum | Datum prüfen |
| Das Angebot ist schon ausgestellt | ausgestellte Angebote sind unveränderlich – kopieren |
| Aus diesem Angebot gibt es schon eine Rechnung | bereits umgewandelt; Rechnung über den Verweis öffnen |
| Das Angebot wurde abgelehnt | erst wieder auf „offen“ stellen |
| Die Kleinunternehmer-Einstellung hat sich … geändert | Entwurf öffnen und speichern |
| Angebote brauchen ein anderes Präfix als Rechnungen | in den Einstellungen ein eigenes Präfix wählen |
