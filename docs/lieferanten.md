# Lieferanten

Unter **Lieferanten** stehen die Kontakte zu deinen Ausgabenbelegen – mit Anschrift, E-Mail, Telefon, USt-IdNr.,
IBAN und Notizen, dazu je Lieferant die Belege und die Ausgaben je Jahr.

## Wie Lieferanten entstehen

- **Automatisch:** Jeder Ausgabenbeleg wird beim Speichern über den Namen im Feld *Lieferant* einem Lieferanten
  zugeordnet – egal ob von Hand erfasst, aus einer hochgeladenen E-Rechnung, aus einer Bankbuchung (Regel oder
  gelerntes Muster) oder von Stripe. Groß- und Kleinschreibung sowie Leerzeichen am Rand zählen nicht. Gibt es den
  Namen noch nicht, wird ein neuer Lieferant angelegt (die Meldung sagt das).
- **Von Hand:** *Lieferanten → Neuer Lieferant*. Jeder Name darf nur einmal vorkommen.
- **Beim Update:** Bestehende Ausgabenbelege wurden einmalig übernommen – je Schreibweise ein Lieferant mit
  fortlaufender Nummer (`L-00001` …), USt-IdNr. aus den Belegen.
- USt-IdNr. und IBAN werden aus E-Rechnungen und Bankbuchungen ergänzt, solange sie beim Lieferanten leer sind;
  eine ungültige IBAN (Prüfziffer) wird nicht übernommen.
- Einnahmebelege (Zahler) haben keinen Lieferanten.

Im Belegformular schlägt das Feld *Lieferant* beim Tippen die vorhandenen (nicht archivierten) Lieferanten vor;
*Lieferant öffnen* führt zum Kontakt, *Beleg erfassen* auf der Lieferantenseite legt einen Beleg mit vorausgefülltem
Namen an.

## Name und Belege

Ein Beleg behält den Namen, wie er auf ihm steht. Benennst du einen Lieferanten um, bleiben seine Belege verknüpft –
auch wenn du sie später bearbeitest, solange du den Namen am Beleg nicht änderst. Änderst du den Namen am Beleg,
wird er neu zugeordnet.

## Überweisen per QR-Code

Ein **offener Ausgabenbeleg** (nicht bezahlt, Betrag über 0) zeigt auf seiner Seite einen **GiroCode** (EPC-QR-Code),
den Banking-Apps einlesen: Empfänger, IBAN, Betrag und Verwendungszweck sind dann vorausgefüllt – bitte in der App
prüfen und freigeben. Billbird löst selbst keine Zahlung aus (der Bankzugang ist nur lesend); sobald die Abbuchung
im [Bankabgleich](bank.md) auftaucht, wird der Beleg bezahlt.

| Angabe | woher |
|---|---|
| Empfänger | Name auf dem Beleg |
| IBAN | aus der angehängten E-Rechnung, sonst vom Lieferanten |
| Betrag | Bruttobetrag des Belegs; bei einer E-Rechnung mit abweichendem Zahlbetrag (z. B. nach Anzahlung) dieser, solange der Beleg ihren Gesamtbetrag trägt |
| Verwendungszweck | Zahlungsreferenz der E-Rechnung, sonst die Rechnungsnummer des Lieferanten, sonst die eigene Belegnummer |

Fehlt die IBAN oder ist sie ungültig (Prüfziffer), steht dort ein Hinweis mit Link zum Lieferanten. Der Code folgt
EPC069-12 (Version 002, ohne BIC); Empfänger und Verwendungszweck werden bei Bedarf auf 70 bzw. 140 Zeichen gekürzt.

## Doppelte zusammenführen

Bankbuchungen und Rechnungen schreiben Namen oft unterschiedlich („Hosting AG“, „HOSTING AKTIENGESELLSCHAFT“). Auf
der Seite des überzähligen Lieferanten unter *Zusammenführen* den richtigen wählen:

- alle Belege und [Ansprechpartner](ansprechpartner.md) wandern zum gewählten Lieferanten,
- dort leere Angaben (Anschrift, E-Mail, USt-IdNr., IBAN …) werden ergänzt, Notizen angehängt,
- der Name wird als **weitere Schreibweise** gemerkt: künftige Belege mit diesem Namen landen direkt beim richtigen
  Lieferanten. Eine Schreibweise lässt sich dort wieder entfernen.

Das Zusammenführen lässt sich nicht rückgängig machen und wird im Änderungsprotokoll vermerkt.

## Archivieren und Löschen

*Archiviert* blendet einen Lieferanten aus Liste und Vorschlägen aus (Belege bleiben verknüpft; Liste mit
*archivierte zeigen*). Löschen geht nur ohne Belege.

## Einstellungen

*Einstellungen → Rechnungen → Nummernkreise → Präfix Lieferantennummer* (Standard `L-`); gilt für neue Lieferanten.

Als CSV exportieren oder aus einem anderen Programm importieren: siehe [Kunden und Lieferanten als CSV](kontakte-csv.md).
