# Skonto

Skonto ist ein Abzug, den der Kunde machen darf, wenn er innerhalb einer kurzen Frist zahlt – z. B. „2 % Skonto bei
Zahlung innerhalb von 7 Tagen, sonst netto in 14 Tagen“. Anders als ein [Rabatt](rabatte.md) steht er nicht im
Rechnungsbetrag: Die Rechnung lautet über den vollen Betrag, und erst die rechtzeitige Zahlung mindert das Entgelt.

## Einrichten

- **Einstellungen → Rechnungen → Zahlungsbedingungen:** *Skonto %* und *Skontofrist (Tage)* sind die Vorgabe für neue Rechnungen
  (beides leer = kein Skonto). Die Frist zählt ab Rechnungsdatum und darf nicht länger sein als das Zahlungsziel.
- **Je Kunde:** im Kundenformular unter *Zahlungsbedingungen*: Skonto *wie Vorgabe*, *kein Skonto* oder ein
  *eigenes* (Prozentsatz und Frist), dazu ein eigenes **Zahlungsziel** (leer = Vorgabe). Neue Rechnungen an den
  Kunden übernehmen das Skonto; wählst du im Rechnungsentwurf einen anderen Kunden, werden seine Werte eingesetzt.
  Ohne eingetragenes Fälligkeitsdatum gilt beim Festschreiben das Zahlungsziel des Kunden. Die Skontofrist darf
  nicht länger sein als das für den Kunden geltende Zahlungsziel. Bestehende Rechnungen bleiben unverändert.
- **Je Rechnung:** im Rechnungsentwurf *Skonto %* und *Skonto innerhalb (Tage)* ändern oder leeren.
- Prozentsatz unter 100 % mit höchstens zwei Nachkommastellen, Frist 1 bis 365 Tage, beides zusammen. Endet die
  Skontofrist nach der Fälligkeit, lässt sich die Rechnung nicht festschreiben.
- Rechnungen, die schon beim Festschreiben bezahlt sind (Bankbuchung, Stripe, API mit `paid_at`), erhalten kein
  Skonto. Kopien übernehmen das Skonto der Vorlage, Stornorechnungen haben keins, Rechnungen aus Angeboten,
  wiederkehrenden Vorlagen und der API erhalten die Bedingungen des Kunden bzw. die Vorgabe.

## Auf der Rechnung

- **PDF:** unter den Summen „Bei Zahlung bis zum 14.12.2026 können Sie 2 % Skonto (6,38 €) abziehen und 312,62 €
  überweisen.“ Das Skonto wird vom Gesamtbetrag (brutto) berechnet und kaufmännisch auf Cent gerundet. Der GiroCode
  enthält weiterhin den vollen Betrag.
- **E-Rechnung:** In der Zahlungsbedingung (BT-20) steht zuerst die maschinenlesbare Zeile im Format der XRechnung,
  `#SKONTO#TAGE=7#PROZENT=2.00#`, danach der Text für Menschen.
- **E-Mail:** Platzhalter `{skonto}` für denselben Hinweis (siehe [E-Mail](email.md)).
- Prozentsatz und Frist sind nach dem Festschreiben unveränderlich wie der übrige Beleg (GoBD).

## Zahlungseingang

Der Kunde überweist den gekürzten Betrag. Danach ist die Rechnung zunächst teilweise bezahlt; der Rest wird als
Skonto abgezogen:

- **Automatisch beim Bankabgleich**, wenn die Zahlung der Rechnung zugeordnet wird (Rechnungsnummer im
  Verwendungszweck), sie bis zum letzten Skontotag gebucht ist und der Rest nicht höher ist als das Skonto.
- **Von Hand** auf der Rechnungsseite mit *Rest als Skonto ausbuchen* – z. B. bei einer von Hand erfassten Zahlung
  oder wenn der Kunde nach Ablauf der Frist trotzdem Skonto abgezogen hat (die Seite weist darauf hin; ob du das
  akzeptierst, entscheidest du).

Der Rest darf höchstens **1 Cent** über dem berechneten Skonto liegen (Rundung beim Kunden). Hat der Kunde mehr
abgezogen, bleibt der Rest offen – dann nachfordern oder [mahnen](mahnwesen.md). Ohne vorherige Zahlung gibt es kein
Skonto.

Die Rechnung ist danach **bezahlt** am Tag der letzten Zahlung. Die Rechnungsseite zeigt den Abzug mit seinem Anteil
Netto und Umsatzsteuer. *Skonto zurücknehmen* öffnet die Rechnung wieder; wird eine Zahlung zurückgenommen, entfällt
auch das Skonto.

## EÜR und Umsatzsteuer (Hilfe, keine Steuerberatung)

- **EÜR:** Einnahme ist nur, was tatsächlich gezahlt wurde (§ 11 EStG) – im Beispiel 312,62 €, nicht 319,00 €. Das
  Skonto ist keine Einnahme und erscheint nicht in der EÜR oder den Auswertungen.
- **Umsatzsteuer:** Skonto mindert nachträglich das Entgelt und damit die Umsatzsteuer (§ 17 UStG). Billbird teilt den
  Abzug wie eine Zahlung anteilig in Netto und Umsatzsteuer (im Beispiel 5,36 € + 1,02 €); bei Rechnungen mit mehreren
  Steuersätzen im Verhältnis der Gesamtbeträge. Bei Ist-Versteuerung zählt ohnehin nur die erhaltene Zahlung samt
  ihrem Steueranteil. Die Rechnung selbst wird nicht geändert – eine Rechnungsberichtigung ist für Skonto nicht nötig,
  wenn die Bedingung auf der Rechnung steht.
- Für Kleinunternehmer (§ 19 UStG) gibt es keine Umsatzsteuer; das Skonto mindert nur die Einnahme.

## Storno

Wird eine mit Skonto bezahlte Rechnung storniert, ist der tatsächlich gezahlte Betrag zu erstatten (im Beispiel
312,62 €), siehe [Storno und Erstattung](rechtliches.md#storno-und-erstattung).
