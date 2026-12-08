# Rabatte

Rechnungen, Angebote und wiederkehrende Rechnungen kennen zwei Rabatte in **Prozent** (0 bis 100, höchstens zwei
Nachkommastellen):

- **je Position** – Spalte *Rabatt %* in der Positionstabelle,
- **auf die Gesamtsumme** – Feld *Rabatt auf die Gesamtsumme %* über den Summen.

Beide lassen sich kombinieren. Die Summen im Formular rechnen sofort mit; gespeichert und berechnet wird immer auf dem
Server. Beim Kopieren einer Rechnung oder eines Angebots, beim Umwandeln eines Angebots in eine Rechnung, bei
Stornorechnungen und bei Rechnungen aus Vorlagen werden die Rabatte übernommen. Über die [API](api.md) heißen die
Felder `items[].discount` und `discount`.

Einen **festen Betrag** als Nachlass (z. B. „−50 € Treuerabatt“) erfasst du als eigene Position mit negativem Preis.

## So wird gerechnet

Alle Beträge in ganzen Cent, jeder Rundungsschritt kaufmännisch (ab einem halben Cent weg von null):

1. Zeilenbetrag = Menge × Einzelpreis, gerundet.
2. Positionsrabatt = Zeilenbetrag × Prozentsatz, gerundet; Zeilenbetrag nach Rabatt = Differenz.
3. Die Zeilenbeträge werden je Steuersatz summiert.
4. Rabatt auf die Gesamtsumme: **je Steuersatz** Summe × Prozentsatz, gerundet, abgezogen. So bleibt die
   Steuerbasis jedes Satzes richtig, wenn eine Rechnung 19 % und 7 % mischt.
5. Umsatzsteuer je Satz auf die verbleibende Basis, gerundet.

Beispiel (Nettopreise): 3 × 99,99 € = 299,97 €, 10 % Positionsrabatt = 30,00 € → 269,97 €; 5 % auf alles = 13,50 €
→ netto 256,47 €; 19 % USt = 48,73 €; Gesamtbetrag 305,20 €.

Bei **Bruttopreisen** gelten dieselben Schritte auf die Bruttobeträge; die Steuer wird erst danach je Satz aus dem
Bruttobetrag herausgerechnet. Der Gesamtbetrag bleibt so centgenau, wie er auf dem Beleg steht.

**Kleinunternehmer** (§ 19 UStG): ohne Umsatzsteuer, der Rabatt mindert direkt den Gesamtbetrag.

## Auf dem Beleg

- PDF: eine Spalte *Rabatt* (nur wenn eine Position einen Rabatt hat), die Spalte *Gesamt* zeigt den Betrag nach
  Rabatt; bei einem Gesamtrabatt stehen über den Summen *Zwischensumme* und *abzgl. … % Rabatt*.
- E-Rechnung (XML, EN 16931): Positionsrabatte als Nachlass auf Positionsebene, der Gesamtrabatt als Nachlass auf
  Belegebene je Steuersatz (mit Steuerkategorie), jeweils mit Grundcode 95 („Rabatt“) und der Summe aller Nachlässe
  (`AllowanceTotalAmount`). Bei Nettopreisen stehen Prozentsatz und Basis dabei; bei Bruttopreisen nur der
  herausgerechnete Nettobetrag, weil Basis × Prozentsatz dort nicht centgenau dem Nettobetrag entspricht.
- Festgeschriebene Rechnungen und ausgestellte Angebote: Rabatte sind wie alle Beträge unveränderlich (GoBD).

## Rechtliches (Hilfe, keine Steuerberatung)

Ein Rabatt, der schon auf der Rechnung abgezogen ist, mindert direkt das Entgelt; die Umsatzsteuer wird vom
geminderten Betrag berechnet. **Skonto** (Abzug bei Zahlung innerhalb einer Frist) ist etwas anderes: Er steht nicht
im Rechnungsbetrag, sondern muss als Zahlungsbedingung angegeben werden (§ 14 Abs. 4 Nr. 7 UStG) und mindert das
Entgelt erst bei Zahlung (§ 17 UStG), siehe [Skonto](skonto.md).
