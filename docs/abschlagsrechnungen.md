# Abschlags- und Schlussrechnungen

Bei größeren Aufträgen lässt sich ein Teil des Entgelts vorab oder während der Arbeit abrechnen
(**Abschlagsrechnung**, auch Anzahlungsrechnung). Am Ende führt die **Schlussrechnung** die gesamte Leistung auf und
zieht die Abschläge mit ihrer Umsatzsteuer wieder ab, sodass nur der Rest zu zahlen ist.

> Hilfe, keine Steuerberatung. Die Darstellung folgt § 14 Abs. 5 UStG und Abschnitt 14.8 UStAE; im Zweifel
> Steuerberatung fragen.

## Ablauf mit einem Angebot

1. **Angebot ausstellen** wie gewohnt ([Angebote](angebote.md)).
2. Auf der Angebotsseite unter *Abschlag … % → Abschlagsrechnung erstellen* einen Prozentsatz eingeben (über 0 und
   unter 100, höchstens zwei Nachkommastellen). Es entsteht ein **Rechnungsentwurf der Art „Abschlagsrechnung“** mit
   je Steuersatz des Angebots einer Position „Abschlag 30 % auf Angebot AN-… vom …“. Der Betrag ist der Anteil an
   der Summe des Angebots nach Rabatt (netto, bei Bruttopreisen brutto, kaufmännisch auf Cent gerundet). Kunde,
   Betreff, Kategorie und Projekt kommen aus dem Angebot.
3. Entwurf prüfen und **festschreiben**. Weitere Abschläge genauso; die Angebotsseite listet alle Abschläge mit
   Status und – sobald vorhanden – der Schlussrechnung.
4. **Schlussrechnung erstellen** (der Knopf *In Rechnung umwandeln* heißt so, sobald es Abschläge gibt): Der Entwurf
   enthält alle Positionen des Angebots und zieht **alle festgeschriebenen, nicht stornierten und noch nicht
   abgezogenen** Abschläge zum Angebot ab. Positionen an die tatsächlich erbrachte Leistung anpassen, Leistungsdatum
   eintragen, festschreiben.

## Ohne Angebot

Im Rechnungsformular unter **Belegart** *Abschlagsrechnung* oder *Schlussrechnung* wählen. Bei der Schlussrechnung
erscheinen darunter die abziehbaren Abschlagsrechnungen des gewählten Kunden (festgeschrieben, nicht storniert, in
keiner anderen festgeschriebenen Schlussrechnung abgezogen) zum Ankreuzen. Wer den Kunden wechselt, speichert einmal,
damit die Liste passt.

## Was auf den Dokumenten steht

**Abschlagsrechnung**

- Titel „Abschlagsrechnung“, eigene Nummer aus dem normalen Rechnungsnummernkreis, alle Pflichtangaben wie bei
  jeder Rechnung, Umsatzsteuer je Satz.
- Es wird **kein Leistungsdatum unterstellt** (bei normalen Rechnungen gilt ein leeres Leistungsdatum als
  Rechnungsdatum). Ist ein Leistungszeitraum eingetragen, steht er als „Leistung voraussichtl.“ auf dem PDF.
- Hinweis, dass der Betrag in der Schlussrechnung abgezogen wird.
- E-Rechnung mit Rechnungsart **326** (Teilrechnung), zulässig in EN 16931 und XRechnung.

**Schlussrechnung**

- Titel „Schlussrechnung“, E-Rechnung mit Rechnungsart **380**.
- Die Positionen beschreiben die **gesamte Leistung**. Darunter folgt je Abschlagsrechnung und Steuersatz eine
  feste Position „Abzüglich Abschlagsrechnung RE-… vom … (Anteil 19 % USt.)“ mit dem negativen Betrag – netto, wie in
  der Abschlagsrechnung ausgewiesen (bei Bruttopreisen brutto). Diese Positionen erzeugt Billbird beim Speichern; im
  Formular erscheinen sie nicht als Zeilen und lassen sich nicht von Hand ändern.
- Summen, Umsatzsteuer je Satz, GiroCode und Zahlbetrag beziehen sich damit auf den **verbleibenden Betrag**.
- Eine **Aufstellung der Abschläge** zeigt gesamte Leistung, jeden Abschlag mit Netto, Umsatzsteuer und Brutto sowie
  den verbleibenden Betrag (§ 14 Abs. 5 Satz 2 UStG: abgezogene Entgelte und die darauf entfallende Steuer). Die
  gesamte Leistung ist die Summe aus verbleibendem Betrag und Abschlägen – so geht die Aufstellung centgenau auf, auch
  wenn die Steuer der einzelnen Rechnungen auf Cent gerundet wurde.
- In der E-Rechnung stehen die Abzüge als Positionen mit negativem Betrag im jeweiligen Steuersatz; so stimmen
  Steuerbeträge je Satz und Zahlbetrag maschinenlesbar.

Als **Kleinunternehmer** (§ 19 UStG) gibt es weder auf Abschlägen noch auf der Schlussrechnung Umsatzsteuer; die
Aufstellung zeigt nur Beträge.

## Regeln und Grenzen

- Abgezogen werden die Abschläge **mit ihrem Rechnungsbetrag**. Ist eine Abschlagsrechnung (noch) nicht oder nur
  teilweise bezahlt, bleibt sie als Forderung offen und wird wie jede Rechnung gemahnt bzw. zugeordnet; das Formular
  und die Rechnungsseite zeigen den gezahlten Betrag an. Wurde ein Abschlag nie gezahlt und soll in der
  Schlussrechnung mit eingefordert werden, die Abschlagsrechnung vorher **stornieren** – dann steht der volle
  Betrag in der Schlussrechnung.
- Ein Abschlag kann nur in **einer** Schlussrechnung abgezogen werden. Das wird beim Speichern und beim Festschreiben
  geprüft (auch wenn zwei Entwürfe denselben Abschlag enthalten).
- Kunde, Kleinunternehmer-Einstellung und Währung von Abschlag und Schlussrechnung müssen übereinstimmen.
- Eine Schlussrechnung mit Abzügen kann **keinen Rabatt auf die Gesamtsumme** haben (er würde auch die Abzüge
  mindern); Positionsrabatte gehen. Hat das Angebot einen Gesamtrabatt, wird er in der Schlussrechnung als Rabatt je
  Position übernommen – dabei können sich gegenüber dem Angebot Rundungscents ergeben. Haben die Positionen schon
  eigene Rabatte, lässt sich die Schlussrechnung nicht automatisch erzeugen; dann von Hand anlegen.
- Die Abzüge dürfen den Betrag der Schlussrechnung nicht übersteigen; ein Zahlbetrag von 0,00 € ist möglich. Eine
  Schlussrechnung über 0,00 € ist mit dem Festschreiben erledigt (Status *bezahlt* zum Rechnungsdatum, ohne Zahlung
  und ohne Zahlungsvermerk auf dem Beleg); sie wird weder überfällig noch gemahnt.
- **Stornieren:** Eine abgezogene Abschlagsrechnung lässt sich erst stornieren, wenn die Schlussrechnung storniert
  ist. Das Storno der Schlussrechnung kehrt auch die Abzugspositionen um; die Abschläge sind danach wieder frei für
  eine neue Schlussrechnung.
- **Kopieren:** Die Kopie einer Abschlagsrechnung ist wieder eine Abschlagsrechnung (z. B. für den nächsten Abschlag);
  die Kopie einer Schlussrechnung ist eine normale Rechnung ohne Abzüge.
- **EÜR und Auswertungen** zählen wie immer nach Zahlungseingang (§ 11 EStG): der Abschlag, wenn er bezahlt wird,
  die Schlussrechnung mit ihrem verbleibenden Betrag. Nichts wird doppelt erfasst.
- In der Rechnungsliste sind Abschlags- und Schlussrechnungen mit *Abschlag* bzw. *Schluss* markiert; im CSV-Export
  steht die Belegart in der Spalte *Art*, in der [API](api.md) im Feld `doc_type`.
