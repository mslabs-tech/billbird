# Mahnwesen

Unter *Mahnwesen* stehen alle festgeschriebenen Rechnungen, die noch (ganz oder teilweise) offen sind und deren
Fälligkeit überschritten ist, älteste zuerst. Von dort oder von der Rechnungsseite aus erstellst du eine
**Zahlungserinnerung** oder die **1., 2. oder 3. Mahnung**, siehst sie als PDF an und versendest sie per E-Mail.

> Rechtliche Hinweise in Billbird und hier sind eine Hilfe, keine Rechtsberatung.

## Ablauf

1. Eine Rechnung erscheint in der Übersicht ab dem Tag **nach** ihrer Fälligkeit (Zahlungsziel aus den
   Einstellungen bzw. der Rechnung). Angezeigt werden Tage überfällig, offener Betrag (nach Teilzahlungen), das
   letzte Schreiben und der nächste Schritt.
2. **Erstellen:** In der Übersicht legt *„… erstellen“* die nächste Stufe mit heutigem Datum an. Auf der
   Rechnungsseite (Abschnitt *Mahnungen*) lassen sich Stufe und Datum wählen; Stufen dürfen übersprungen werden
   (z. B. gleich die 1. Mahnung), aber nie wiederholt oder zurückgestuft. Das Datum darf nicht vor dem letzten
   Schreiben und muss nach der Fälligkeit liegen.
3. Beim Erstellen werden offener Betrag, Gebühr, neue Frist und Text aus den Einstellungen übernommen und das PDF
   einmal erzeugt. Danach ist das Schreiben **unveränderlich** (wie eine festgeschriebene Rechnung) und lässt sich
   nicht löschen; es gehört zu den aufzubewahrenden Geschäftsbriefen.
4. **Versenden:** Auf der Rechnungsseite *„… per E-Mail versenden“* (für das jeweils letzte Schreiben). Anhänge sind
   das Mahnschreiben und die Rechnung als PDF. Der Versand steht im Versandprotokoll der Rechnung; in der Übersicht
   ist ein noch nicht versendetes Schreiben markiert. Ohne Mailserver lässt sich das PDF drucken und per Post schicken.
5. Der nächste Schritt wird in der Übersicht erst wieder angeboten, wenn die Frist des letzten Schreibens
   abgelaufen ist. Nach der 3. Mahnung bleibt nur das gerichtliche Mahnverfahren oder ein Inkassodienst – das
   macht Billbird nicht. Zahlt der Kunde endgültig nicht, den Rest als [Forderungsausfall](forderungsausfall.md)
   ausbuchen; die Rechnung verschwindet dann aus dem Mahnwesen.

**Vorschläge:** Billbird erstellt und versendet Mahnschreiben nie von selbst. Ist der nächste Schritt fällig und
zusätzlich die *Wartezeit* verstrichen (Standard 7 Tage nach der Fälligkeit bzw. nach dem Fristende des letzten
Schreibens), schlägt die Übersicht ihn vor: in den [Hinweisen](hinweise.md) je Rechnung „Zahlungserinnerung
vorgeschlagen: Rechnung … an …, … offen, … Tage überfällig“ (bis zu 10 einzeln, der Rest zusammengefasst) und in
der Mahnliste mit der Markierung *vorgeschlagen*; sonst steht dort „Vorschlag ab …“. Erstellen von Hand ist auch
während der Wartezeit möglich. Der Vorschlag verschwindet, sobald das Schreiben erstellt ist (bis zum Ablauf seiner
Frist plus Wartezeit), die Rechnung bezahlt oder storniert ist oder alle Stufen ausgeschöpft sind.

Sobald die Rechnung vollständig bezahlt ist, verschwindet sie aus der Übersicht und kann nicht mehr gemahnt werden.
Stornierte Rechnungen und Stornorechnungen werden nie gemahnt.

## Das Schreiben

Briefformat wie die Rechnung (DIN 5008, Fensterumschlag, Firmenangaben in der Fußzeile). Rechts stehen Datum,
Rechnungsnummer, Rechnungsdatum, Kundennummer und **Zahlbar bis**. Darunter der Text der Stufe und die Aufstellung:

| Zeile | Inhalt |
|---|---|
| Rechnung … vom … | Rechnungsbetrag |
| bereits gezahlt | Summe der Teilzahlungen (nur wenn vorhanden) |
| Mahngebühren aus früheren Schreiben | Summe der Gebühren früherer Stufen (nur wenn vorhanden) |
| Mahngebühr *Stufe* | Gebühr dieses Schreibens (nur wenn größer 0) |
| **Zu zahlen bis …** | offener Betrag + alle Mahngebühren |

Daneben ein GiroCode über den Gesamtbetrag mit der Rechnungsnummer als Verwendungszweck (wenn eine IBAN
eingetragen ist).

## Einstellungen

Unter *Einstellungen → Mahnwesen*:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Neue Zahlungsfrist (Tage) | 7 | Frist ab Datum des Schreibens, 1–90 Tage |
| Vorschlag nach (Tagen) | 7 | Wartezeit nach Fälligkeit bzw. Fristende, bevor der nächste Schritt vorgeschlagen wird, 0–60 Tage |
| Gebühr je Stufe | 0,00 € | Mahngebühr der Zahlungserinnerung und der 1.–3. Mahnung, 0 bis 1.000,00 € |
| Text je Stufe | Mustertext | Brieftext; leer = Mustertext |
| E-Mail-Betreff, E-Mail-Text | Mustertext | Vorlage für den Versand |

Platzhalter in Brief- und E-Mail-Texten:

| Platzhalter | Wert |
|---|---|
| `{stufe}` | z. B. „1. Mahnung“ |
| `{nummer}`, `{datum}`, `{faellig}` | Rechnungsnummer, Rechnungsdatum, ursprüngliche Fälligkeit |
| `{betrag}` | Rechnungsbetrag |
| `{offen}` | noch offener Rechnungsbetrag |
| `{gebuehr}` | alle Mahngebühren bis einschließlich dieses Schreibens |
| `{gesamt}` | offener Betrag + Mahngebühren |
| `{frist}` | neue Zahlungsfrist |
| `{firma}`, `{kunde}`, `{ansprechpartner}` | nur in der E-Mail |

Änderungen an Gebühren und Texten gelten nur für neue Schreiben; bereits erstellte bleiben, wie sie sind.

## Zahlungseingang nach einer Mahnung

Mahngebühren gehören nicht zur Rechnung: Der offene Betrag der Rechnung ändert sich durch eine Mahnung nicht.

- Zahlt der Kunde den Rechnungsbetrag, wird er wie gewohnt zugeordnet ([Bankabgleich](bank.md#automatischer-abgleich)).
- Zahlt er zusätzlich die Mahngebühr, verbucht die Zuordnung zur Rechnung nur den offenen Betrag und weist auf den
  Mehrbetrag hin. Die Gebühr erfasst du als **sonstige Einnahme** unter *Belege* mit 0 % Umsatzsteuer.

## Rechtliches (Hilfe, keine Rechtsberatung)

- **Verzug** (§ 286 BGB): Der Kunde kommt in Verzug durch eine Mahnung nach Fälligkeit; ohne Mahnung, wenn ein
  Zahlungstermin nach dem Kalender **vereinbart** war (ein einseitig in die Rechnung geschriebenes Datum reicht dafür
  in der Regel nicht), spätestens 30 Tage nach Fälligkeit und Zugang der Rechnung – bei Verbrauchern nur, wenn die
  Rechnung auf diese Folge hinweist.
- **Mahngebühren** sind Schadenersatz für den Verzug: ersetzt werden nur tatsächliche Kosten (z. B. Porto, Material),
  keine Arbeitszeit; Pauschalen sollten sich daran orientieren. Das Schreiben, das den Verzug erst auslöst (oft die
  Zahlungserinnerung bzw. 1. Mahnung), ist nicht ersatzfähig. Deshalb sind alle Gebühren standardmäßig 0.
- **Umsatzsteuer:** Mahngebühren und Verzugszinsen sind kein Entgelt für eine Leistung und damit nicht
  umsatzsteuerbar (Abschn. 1.3 Abs. 6 UStAE). In der EÜR sind sie Betriebseinnahmen.
- **Verzugszinsen** (§ 288 BGB: 5 Prozentpunkte über dem Basiszinssatz, ohne Verbraucherbeteiligung 9 Prozentpunkte)
  und die **Verzugspauschale von 40 €** gegenüber Unternehmen (§ 288 Abs. 5 BGB) rechnet Billbird noch nicht aus; bei
  Bedarf im Text erwähnen.
- **Aufbewahrung:** Mahnschreiben sind abgesandte Geschäftsbriefe (6 Jahre, siehe
  [Rechtliches](rechtliches.md#aufbewahrungsfristen)); sie liegen unveränderlich in der Datenbank und damit im Backup.

## Fehlersuche

| Meldung | Ursache |
|---|---|
| „… ist am … noch nicht überfällig“ | Datum des Schreibens liegt am oder vor dem Fälligkeitstag |
| „Es gibt schon eine …; die nächste Stufe muss höher sein“ | diese oder eine höhere Stufe wurde schon erstellt |
| „Das Datum liegt vor der …“ | das Schreiben wäre älter als das vorige |
| „Die Rechnung ist nicht mehr offen“ | vollständig bezahlt oder storniert |
| Rechnung fehlt in der Übersicht | noch nicht überfällig, Entwurf, bezahlt, storniert oder eine Stornorechnung |
| Versand fehlgeschlagen | siehe [E-Mail-Versand](email.md); der Fehler steht im Versandprotokoll |
