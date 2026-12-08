# Forderungsausfall

Zahlt ein Kunde endgültig nicht – etwa nach Insolvenz, erfolgloser Vollstreckung oder Verjährung –, buchst du den
offenen Rest der Rechnung als **Forderungsausfall** aus. Die Rechnung selbst bleibt unverändert (GoBD), gilt danach
aber als erledigt: Sie erscheint nicht mehr unter den offenen Rechnungen, im Mahnwesen oder in den Hinweisen.

> Hilfe, keine Steuerberatung: Ob und ab wann eine Forderung uneinbringlich ist, im Zweifel mit der Steuerberatung
> klären. Eine Rechnung, die von Anfang an falsch war, wird nicht ausgebucht, sondern storniert.

## Ablauf

1. Rechnung öffnen → *Forderungsausfall ausbuchen* (nur bei festgeschriebenen, offenen Rechnungen).
2. **Datum** (Standard heute) und optional einen **Grund** (höchstens 500 Zeichen) eintragen → *Ausbuchen*.
3. Billbird bucht den gesamten offenen Rest aus. Die Rechnung zeigt den Status **ausgebucht**, in der Summe die
   Zeile *als Forderungsausfall ausgebucht* und darunter Betrag, Aufteilung in Netto und Umsatzsteuer, Datum und Grund.

Das Datum darf nicht in der Zukunft, nicht vor dem Rechnungsdatum und nicht vor der letzten Zahlung liegen.
Teilzahlungen bleiben erhalten; ausgebucht wird nur, was noch offen ist.

## Zurücknehmen

Zahlt der Kunde doch noch (z. B. eine Quote aus dem Insolvenzverfahren), auf der Rechnung *Ausbuchung zurücknehmen*.
Die Rechnung ist dann wieder offen mit dem alten Rest, und die Zahlung wird wie gewohnt erfasst (von Hand oder per
Bankabgleich). Wird eine Teilzahlung zurückgenommen, öffnet das die Rechnung ebenfalls wieder und entfernt die
Ausbuchung.

Eine ausgebuchte Rechnung lässt sich nicht stornieren; dafür zuerst die Ausbuchung zurücknehmen.

## Steuerliche Wirkung

- **EÜR:** Billbird rechnet nach Zahlungseingang (§ 11 EStG). Der ausgebuchte Betrag ist nie geflossen, war also nie
  Einnahme und wird auch keine Ausgabe – die EÜR ändert sich nicht.
- **Umsatzsteuer:** Der Ausfall wird wie eine Zahlung im Verhältnis der Rechnung in Netto und Umsatzsteuer
  aufgeteilt (kumuliert gerundet, zusammen mit den Zahlungen genau Netto und Steuer der Rechnung). Das ist die
  Berichtigung nach § 17 Abs. 2 Nr. 1 UStG; sie ist vor allem bei Soll-Versteuerung wichtig, wo die Umsatzsteuer
  schon mit der Rechnung fällig war. Bei Ist-Versteuerung ist für den nie gezahlten Betrag keine Umsatzsteuer
  angefallen. Als Kleinunternehmer (§ 19 UStG) gibt es keine Umsatzsteuer; die Aufteilung entfällt.
- Wird die Ausbuchung zurückgenommen und später gezahlt, gilt die Zahlung ganz normal als Einnahme an ihrem Tag.

## Wo es sonst auftaucht

- **Rechnungsliste:** Status *ausgebucht*; der Reiter *bezahlt* enthält auch ausgebuchte Rechnungen (beide sind
  erledigt).
- **API:** `status` ist `paid`, `written_off_cents` nennt den ausgebuchten Betrag, `paid_at` den Tag der Ausbuchung
  (siehe [API](api.md)).
- **Änderungsprotokoll:** Ausbuchen und Zurücknehmen werden mit Benutzer, Betrag und Grund protokolliert.
