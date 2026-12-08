# Steuerschätzung und Rücklage

Unter *Auswertungen → Steuerschätzung* schätzt Billbird die Einkommensteuer auf den Gewinn und zeigt, wie viel
du zurücklegen solltest. **Das ist eine grobe Orientierung, keine Steuerberechnung und keine Steuerberatung.** Das
Finanzamt rechnet mit allen Angaben der Steuererklärung; die tatsächliche Steuer kann deutlich abweichen.

## Rechenweg

1. **Gewinn** laut [EÜR](rechtliches.md) des gewählten Jahres (nach Zahlungsdatum, inklusive AfA).
2. **Hochrechnung** im laufenden Jahr: Gewinn bisher × Tage des Jahres ÷ bisherige Tage. In den ersten 13 Tagen
   des Jahres wird nicht hochgerechnet (zu wenig Daten). Für abgeschlossene Jahre gilt der Gewinn des Jahres.
3. **Zu versteuerndes Einkommen** = hochgerechneter Gewinn + weitere Einkünfte − Abzüge (nicht unter 0, auf volle
   Euro abgerundet).
4. **Einkommensteuer** nach dem Tarif des § 32a Abs. 1 EStG, auf volle Euro abgerundet; bei Zusammenveranlagung
   das Splittingverfahren (doppelte Steuer auf die Hälfte).
5. **Solidaritätszuschlag** 5,5 % der Einkommensteuer, aber erst über der Freigrenze und dort höchstens 11,9 % des
   Betrags über der Freigrenze (Milderungszone).
6. **Kirchensteuer** (wenn angegeben) 8 % bzw. 9 % der Einkommensteuer – vereinfacht, ohne Kinderfreibeträge und
   Kappung.
7. **Rücklage:** Im laufenden Jahr entfällt rechnerisch der Anteil „bisherige Tage ÷ Tage des Jahres“ der
   Jahressteuer auf die Zeit bis heute. Davon gehen die schon gezahlten Vorauszahlungen ab (nicht unter 0). Dazu
   steht die voraussichtliche Nachzahlung bzw. Erstattung fürs ganze Jahr (Jahressteuer − Vorauszahlungen).

Gerechnet wird nur mit ganzen Zahlen (Cent bzw. volle Euro), wie bei allen Beträgen in Billbird.

## Hinterlegte Tarife

| Jahr | Grundfreibetrag | Soli-Freigrenze (einzeln / zusammen) | Grundlage |
|---|---|---|---|
| 2025 | 12.096 € | 19.950 € / 39.900 € | § 32a EStG i. d. F. des Steuerfortentwicklungsgesetzes |
| 2026 | 12.348 € | 20.350 € / 40.700 € | § 32a EStG ab Veranlagungszeitraum 2026 |

Ein Tarif wird erst eingetragen, wenn er verkündet ist (Stand der Prüfung: Dezember 2026; für 2027 gab es nur einen
Regierungsentwurf). Für ein Jahr ohne hinterlegten Tarif rechnet Billbird mit dem jüngsten und sagt das auf der
Seite deutlich. Für frühere Jahre gilt der älteste hinterlegte Tarif.

## Eigene Angaben

Je Jahr lassen sich speichern (alles optional):

| Feld | Bedeutung |
|---|---|
| zusammen veranlagt | Splittingtarif |
| Kirchensteuer | keine, 8 % (Bayern, Baden-Württemberg) oder 9 % (übrige Länder) |
| weitere Einkünfte | z. B. Gehalt, Vermietung, bei Zusammenveranlagung auch die des Ehepartners |
| Abzüge | z. B. Kranken- und Pflegeversicherung, Altersvorsorge, Spenden |
| gezahlte Vorauszahlungen | Einkommensteuer, Soli und Kirchensteuer zusammen, die im Jahr schon gezahlt sind |

Beträge zwischen 0 und 10.000.000 €. Für ein Jahr ohne eigene Angaben gelten die des letzten früheren Jahres als
Vorgabe – außer den Vorauszahlungen, die jedes Jahr neu sind. Die Angaben liegen in einer eigenen Tabelle der
Datenbank (im Backup enthalten), nicht in den Firmeneinstellungen, und erscheinen auf keiner Rechnung.

## Nicht enthalten

Umsatzsteuer (bei Regelbesteuerung die Zahllast getrennt zurücklegen), Gewerbesteuer, Kinderfreibeträge,
Progressionsvorbehalt (z. B. Elterngeld, Kurzarbeitergeld), Abgeltungsteuer auf Kapitalerträge und andere
Sonderregeln.
