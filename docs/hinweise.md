# Hinweise in der Übersicht

Die Startseite (*Übersicht*) sammelt alles, was Aufmerksamkeit braucht, in einer Liste **Hinweise**. Die Hinweise
werden bei jedem Aufruf aus dem aktuellen Stand berechnet: Ist die Ursache behoben, verschwindet der Hinweis von
selbst – wegklicken muss man nur den Versandhinweis, wenn die Rechnung auf anderem Weg zugestellt wurde.

Im Menü steht neben *Übersicht* die Zahl der Hinweise, die etwas zu erledigen geben (Stufe „dringend“ und
„erledigen“). Reine Kenntnis-Hinweise zählen nicht mit.

| Stufe | Hinweis | Verschwindet, wenn … |
|---|---|---|
| dringend | Pflichtangaben für Rechnungen fehlen in den Einstellungen | die Angaben eingetragen sind |
| dringend | Bankfreigabe abgelaufen; Fehler beim letzten Kontoabruf | neu verbunden bzw. der nächste Abruf klappt |
| dringend | Fehler bei einer aktiven wiederkehrenden Rechnung (z. B. Festschreiben fehlgeschlagen) | der nächste Lauf klappt oder die Vorlage inaktiv ist |
| dringend | Fehler beim letzten Stripe-Abruf (nur wenn Stripe eingerichtet ist) | der nächste Abruf klappt |
| dringend | Kleinunternehmer: Umsatz im laufenden Jahr über 100.000 € | – (Einstellung mit „Wechsel gilt ab“ anpassen, siehe [Rechtliches](rechtliches.md#kleinunternehmer--19-ustg)) |
| erledigen | Bankfreigabe läuft in weniger als 14 Tagen ab | neu verbunden |
| erledigen | Rechnung wurde **nicht automatisch versendet** (siehe unten) | die Rechnung versendet, verworfen oder storniert ist |
| erledigen | erwartete Zahlung einer [Bankregel](bank.md#regeln-für-zahlungseingänge) ausgeblieben (z. B. Dauerauftrag gekündigt) | die nächste Zahlung kommt oder die Überwachung abgeschaltet ist |
| erledigen | Stripe-Bewegungen auf der Prüfliste | sie geprüft sind |
| erledigen | Kleinunternehmer: Grenze von 25.000 € überschritten oder nach Hochrechnung knapp erreicht | – |
| erledigen | Mahnvorschlag je Rechnung: nächster Schritt fällig und Wartezeit verstrichen ([Mahnwesen](mahnwesen.md)) | Schreiben erstellt, bezahlt oder storniert |
| Kenntnis | überfällige Rechnungen (Anzahl und offener Betrag) | bezahlt, ausgebucht oder storniert |
| Kenntnis | Bankbuchungen noch nicht zugeordnet | zugeordnet oder ignoriert |
| Kenntnis | Rechnungsentwürfe | festgeschrieben oder gelöscht |
| Kenntnis | Ausgaben im laufenden Jahr ohne Belegdatei | Datei angehängt |

Die Hinweise zur Kleinunternehmergrenze sind eine Hilfe, keine Steuerberatung (Einzelheiten unter
[Rechtliches](rechtliches.md)).

## Kennzahlen

Unter den Hinweisen stehen vier Kennzahlen:

| Kachel | Bedeutung |
|---|---|
| Offen | festgeschriebene, noch nicht (voll) bezahlte Rechnungen; Teilzahlungen sind abgezogen |
| Überfällig | davon die mit überschrittenem Zahlungsziel |
| Einnahmen *Jahr* | alle Einnahmen des laufenden Jahres bis heute **nach Zahlungsdatum**: bezahlte Rechnungen und Einnahme-Belege (z. B. Stripe, Plattform-Auszahlungen, sonstige Einnahmen), Erstattungen abgezogen. Bei Regelbesteuerung netto, als Kleinunternehmer brutto – nach einem Wechsel je Vorgang wie in der EÜR. Dieselbe Zahl wie unter *Auswertungen → Dieses Jahr* und in der EÜR. Darunter der Anteil aus Rechnungen. Unbezahlte Rechnungen zählen noch nicht. |
| Offene Zahlungseingänge | Bankbuchungen, die noch keiner Rechnung, keinem Beleg und keiner Regel zugeordnet sind |

Die Summe nach **Rechnungsdatum** (auch unbezahlter Rechnungen) zeigt die Rechnungsliste mit dem Jahresfilter.

## Nicht automatisch versendet

Sollte eine Rechnung automatisch per E-Mail hinausgehen – aus einer [Bankregel](bank.md#regeln-für-zahlungseingänge)
oder einer wiederkehrenden Rechnung – und das ging nicht (Kunde ohne E-Mail-Adresse, Mailversand nicht eingerichtet,
Mailserver lehnt ab), bleibt die Rechnung gültig, und es entsteht ein Hinweis mit dem Grund. Das gilt auch für
Läufe im Hintergrund (automatischer Kontoabruf, wiederkehrende Rechnungen), die sonst niemand sieht.

Auf der Rechnungsseite steht der Grund noch einmal. Erledigen lässt sich der Hinweis so:

- **Von Hand versenden** (*Per E-Mail versenden* auf der Rechnungsseite) – nach erfolgreichem Versand ist er weg.
- **„Anders zugestellt – Hinweis erledigt“**, z. B. wenn die Rechnung per Post ging. Das steht im Protokoll.
- Wird die Rechnung storniert, entfällt der Hinweis ebenfalls.

Rechnungen aus Stripe nutzen dafür weiter die Stripe-Prüfliste ([Stripe](stripe.md)).
