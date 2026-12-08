# Gestaltung der Dokumente

Rechnungen, Stornorechnungen, Angebote und Mahnungen haben dasselbe Briefformat nach DIN 5008 (Form B, passend für
Fensterumschläge). Unter **Einstellungen → Gestaltung** lassen sich Inhaltsblöcke, Briefpapier und Schrift anpassen, dazu kommen [Textvorlagen](#textvorlagen) und [eigene Felder](#eigene-felder); das Logo steht unter
[Einstellungen → Firma](installation.md#logo).

Alle Änderungen wirken nur auf **künftige** Dokumente: Festgeschriebene Rechnungen, ausgestellte Angebote und erstellte
Mahnungen behalten ihr gespeichertes PDF (GoBD). Die Vorschau eines Entwurfs zeigt immer den aktuellen Stand.

## Inhaltsblöcke

| Block | Inhalt | Standard |
|---|---|---|
| Briefkopf | Firmenname, Anschrift, E-Mail und Telefon oben rechts; auf Folgeseiten die Kopfzeile „Firma · Rechnung Nr.“ | an |
| Absenderzeile | kleine Zeile über der Anschrift, die im Fenster des Umschlags zu sehen ist | an |
| Fußzeile | vier Spalten: Firma, Kontakt, Bankverbindung, Steuernummer/USt-IdNr./Register | an |
| Bankverbindung in der Fußzeile | die dritte Spalte der Fußzeile | an |
| GiroCode | QR-Code zum Überweisen neben den Summen der Rechnung bzw. der Aufstellung der Mahnung | an |

Pflichtangaben bleiben in jeder Kombination auf dem Dokument (Hinweis zur Hilfe, keine Rechtsberatung):

- **Ohne Fußzeile** stehen Steuernummer, USt-IdNr. und Registerangaben (soweit eingetragen) als eine Zeile am Seitenende,
  darunter wie immer die Seitenzahl.
- **Name und Anschrift** deiner Firma müssen im Briefkopf, in der Absenderzeile oder in der Fußzeile stehen. Alle drei
  zugleich abzuschalten lehnt Billbird ab („Name und Anschrift deiner Firma müssen auf jeder Rechnung stehen …“).
- Der Text am Ende der Rechnung (z. B. „Bitte überweisen Sie … auf das unten genannte Konto“) wird nicht angepasst.
  Wer die Bankverbindung ausblendet, ändert den Schlusstext unter *Einstellungen → Rechnungen* entsprechend.

Der GiroCode im [Kundenportal](kundenportal.md#bezahlen) hängt nicht von dieser Einstellung ab.

## Briefpapier

Unter **Gestaltung → Briefpapier** lässt sich ein Bild deines Briefpapiers als Hintergrund der ganzen Seite hochladen:
eines für die **erste Seite** und auf Wunsch ein anderes für die **Folgeseiten**. Ohne Bild für die Folgeseiten
bleiben diese weiß.

- **Format**: PNG oder JPEG, A4 hochkant (Seitenverhältnis 210 : 297, höchstens 1 % Abweichung), mindestens 600 Pixel
  breit, höchstens etwa 2600 × 3700 Pixel und 10 MB. Empfohlen: 2480 × 3508 Pixel (300 dpi).
- **PDF-Vorlagen** gehen nicht direkt – bitte vorher als Bild exportieren (z. B. im Grafik- oder PDF-Programm „Exportieren
  als PNG, 300 dpi“). Grund: Billbird erzeugt PDF/A-Dateien für die Archivierung, und fremde PDF-Seiten lassen sich nicht
  verlässlich PDF/A-gerecht übernehmen.
- Das Bild wird beim Hochladen in ein JPEG umgewandelt: Transparente Stellen werden weiß, Metadaten (z. B. Kamera- oder
  Standortdaten) fallen weg.
- Billbird schreibt Briefkopf, Anschrift, Infoblock, Positionen und Fußzeile an die gewohnten Stellen darüber. Was dein
  Briefpapier schon zeigt (z. B. Firmenname oder Fußzeile), blendest du unter [Inhaltsblöcke](#inhaltsblöcke) aus.
  Das Anschriftfeld (ab 45 mm von oben, links) muss für Fensterumschläge frei bleiben.
- Die Vorschau eines Entwurfs (*PDF ansehen*) zeigt sofort, wie es aussieht.

Briefpapier und Schriften werden sofort gespeichert (ohne *Einstellungen speichern*), liegen in der Datenbank und sind
damit im [Backup](datensicherung.md). Jede Änderung steht im Änderungsprotokoll.

## Schrift

Unter **Gestaltung → Schrift** wählst du die Schrift aller Dokumente:

| Auswahl | Schrift |
|---|---|
| Go Sans (Standard) | eingebaute, gut lesbare serifenlose Schrift |
| Go Mono | eingebaute Schrift mit fester Zeichenbreite (Schreibmaschinen-Anmutung) |
| eigene Schrift | die hochgeladene TrueType-Schrift; erst wählbar, wenn der Schnitt *Normal* hochgeladen ist |

Eine **eigene Schrift** lädst du als TrueType-Datei (`.ttf`, höchstens 5 MB) hoch: *Normal* und optional *Fett* (ohne
fetten Schnitt wird der normale auch für Überschriften und Summen verwendet). Die Auswahl gilt erst nach *Einstellungen
speichern*. Beim Hochladen prüft Billbird:

- **TrueType**: OpenType mit CFF-Umrissen (meist `.otf`), Schriftsammlungen (`.ttc`) und Web-Schriften (`.woff`,
  `.woff2`) gehen nicht.
- **Einbetten erlaubt**: Die Schrift wird in jedes PDF eingebettet (Voraussetzung für PDF/A). Verbietet die
  Lizenzangabe in der Datei das Einbetten („restricted“ oder nur Bitmaps), lehnt Billbird sie ab. Ob du die Schrift
  so verwenden darfst, regelt ihre Lizenz – das prüft Billbird nicht.
- **Alle nötigen Zeichen**: Ziffern, Buchstaben, Umlaute und ß, €, §, Gedankenstrich und weitere Zeichen auf Rechnungen.
  Fehlen welche, nennt die Meldung sie.

Wird die eigene Schrift entfernt, während sie gewählt ist, nutzen neue Dokumente die Standardschrift.

## Textvorlagen

Für Rechnungen und Angebote gibt es neben den Standardtexten aus den Einstellungen beliebig viele **Textvorlagen**:
benannte Sätze aus Betreff, Einleitung und Schlusstext, z. B. „Wartungsvertrag“, „Projektabschluss“ oder
„Abschlagsrechnung“. Verwaltet werden sie unter **Einstellungen → Rechnungen bzw. Angebote → Weitere Textvorlagen**
(Adresse `/settings/vorlagen`).

- **Verwenden**: Im Rechnungs- bzw. Angebotsentwurf unter *Textvorlage* eine Vorlage wählen – Betreff, Einleitung und
  Schlusstext werden durch die der Vorlage ersetzt (auch leere Felder; ein leerer Betreff bedeutet „Rechnung Nr. …“).
  Danach lassen sich die Texte wie gewohnt anpassen. Ohne JavaScript: in der Liste der Vorlagen *Neu mit Vorlage*.
- **Platzhalter** wie in den Einstellungen: `{nummer}`, `{betrag}`, `{datum}`, `{faellig}`, `{skonto}` (Rechnung),
  `{gueltig}` (Angebot).
- Namen sind je Dokumentart eindeutig (höchstens 80 Zeichen); eine Vorlage braucht mindestens Betreff, Einleitung oder
  Schlusstext. Die Dokumentart einer Vorlage lässt sich nachträglich nicht ändern.
- Die Texte werden in den Entwurf **kopiert**: Ändern oder Löschen einer Vorlage wirkt nicht auf vorhandene Entwürfe und
  festgeschriebene Dokumente. Anlegen, Ändern und Löschen stehen im Änderungsprotokoll.
- Briefpapier, Schrift und Inhaltsblöcke gelten für alle Dokumente gemeinsam, nicht je Vorlage. Mahnschreiben haben
  ihre Texte je Mahnstufe unter *Einstellungen → Mahnwesen*.

## Eigene Felder

Unter **Einstellungen → Gestaltung → Eigene Felder** (Adresse `/settings/felder`) legst du zusätzliche Angaben für
**Kunden** oder **Lieferanten** an, z. B. Bestellnummer, Projekt-Kürzel, Kostenstelle oder deine Kundennummer beim
Lieferanten. Jedes Feld erscheint im Formular aller Kontakte dieser Art.

| Einstellung | Bedeutung |
|---|---|
| Bezeichnung | höchstens 20 Zeichen, je Kontaktart eindeutig (Groß-/Kleinschreibung egal) |
| Für | Kunden oder Lieferanten; lässt sich nachträglich nicht ändern |
| Reihenfolge | 0–999, kleinere Zahlen zuerst (im Formular und im Infoblock) |
| Auf Rechnung/Angebot | nur Kundenfelder: Bezeichnung und Wert stehen im Infoblock rechts oben auf Rechnung, Angebot und Mahnung |

- Werte: höchstens 200 Zeichen ohne Zeilenumbruch, bei Feldern auf Dokumenten höchstens 30 Zeichen (Platz im
  Infoblock). Höchstens 3 Felder auf Dokumenten und 20 Felder je Kontaktart. Leere Werte erscheinen nicht.
- Rechnungen und Angebote **übernehmen** die Werte beim Speichern des Entwurfs, wie die Anschrift des Kunden. Eine
  festgeschriebene Rechnung bzw. ein ausgestelltes Angebot behält sie unveränderlich (GoBD), auch wenn sich der Wert
  ändert oder das Feld gelöscht wird. Eine Rechnung aus einem Angebot übernimmt die aktuellen Werte des Kunden,
  eine Stornorechnung die der stornierten Rechnung.
- In der E-Rechnung (XML) stehen die Felder nicht; die Käuferreferenz (Leitweg-ID) bleibt ein eigenes Feld am Kunden.
- **Löschen** entfernt das Feld mit allen Werten. Beim Zusammenführen von Lieferanten werden Werte ergänzt, wo das Ziel
  keinen hat.
- Nicht enthalten in CSV-Export/-Import der Kontakte und in der API.

## Fehlersuche

- **„… muss das Seitenverhältnis von A4 hochkant haben“**: Bild auf 210 × 297 mm zuschneiden bzw. mit 2480 × 3508 Pixeln
  exportieren; Querformat und US-Letter passen nicht.
- **„PDF-Dateien gehen nicht direkt“**: das Briefpapier als PNG oder JPEG exportieren.
- **„Die Lizenz der Schrift erlaubt kein Einbetten“**: eine andere Schrift wählen, z. B. eine unter einer freien Lizenz
  (SIL Open Font License o. Ä.).
- **„Nur TrueType-Schriften (.ttf) gehen“**: viele Schriften gibt es auch als `.ttf`; sonst eine andere Schrift wählen.
- **Text überdeckt das Briefpapier**: Inhaltsblöcke ausblenden oder das Briefpapier so gestalten, dass Anschriftfeld,
  Infoblock (rechts ab 52 mm von oben), Positionsbereich und die unteren 3 cm frei bleiben.
