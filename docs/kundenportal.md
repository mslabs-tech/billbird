# Kundenportal

Kunden rufen ihre Dokumente über einen **geheimen Link** ohne eigenes Konto ab. Es gibt zwei Arten von Links:

| Link | Zeigt | Erzeugen |
|---|---|---|
| **Kunden-Link** | alle festgeschriebenen Rechnungen und Stornorechnungen, ausgestellten Angebote und Mahnschreiben des Kunden – auch solche, die später hinzukommen | Kundenseite → *Link für den Kunden* |
| **Dokument-Link** | genau eine Rechnung, ein Angebot oder eine Mahnung (mit der gemahnten Rechnung) | Rechnungs- bzw. Angebotsseite → *Link für den Kunden*, oder automatisch mit `{link}` im E-Mail-Text |

Entwürfe sind nie abrufbar. Auf der Portalseite stehen je Dokument Nummer, Datum, Betrag, bei Rechnungen der Stand
(offen mit Fälligkeit, bezahlt, storniert) und die Downloads: Rechnungen als PDF und E-Rechnung (XML), dazu der
[Stundennachweis](projekte.md#stundennachweis), wenn mit der Rechnung Zeiten abgerechnet wurden; Angebote und
Mahnungen als PDF – jeweils die beim Festschreiben bzw. Ausstellen gespeicherten Dateien.

## Bezahlen

Zu jeder **offenen** Rechnung des Links (nicht bei bezahlten, stornierten oder Stornorechnungen) zeigt die
Portalseite unter *Offene Rechnungen bezahlen*:

- **Überweisung**: Empfänger, IBAN, BIC, den **noch offenen Betrag** (nach Teilzahlungen) und die Rechnungsnummer als
  Verwendungszweck, dazu einen **GiroCode** (EPC-QR-Code) für die Banking-App. Die Bankverbindung ist die, die beim
  Festschreiben galt und auf der Rechnung steht – eine spätere Änderung in den Einstellungen wirkt nur auf neue
  Rechnungen. Ohne gültige IBAN entfällt dieser Teil.
- **Skonto**: Solange die Skontofrist läuft und noch nichts gezahlt ist, nennt die Seite den Zahlbetrag mit Abzug.
  Der GiroCode enthält immer den vollen offenen Betrag.
- **Mahngebühren**: Wurde die Rechnung mit Gebühren gemahnt, steht ein Hinweis darauf da; die Gebühren sind im
  Betrag und im GiroCode nicht enthalten (so ordnet der Bankabgleich die Zahlung weiter automatisch zu).
- **Online bezahlen** (optional): ein Knopf zu deinem Zahlungsdienst, wenn unter *Einstellungen → Bankverbindung* ein
  **Zahlungslink** eingetragen ist. Platzhalter: `{nummer}` = Rechnungsnummer, `{betrag}` = offener Betrag mit Punkt
  (z. B. `119.00`), `{cent}` = offener Betrag in Cent (z. B. `11900`); eingesetzte Werte sind URL-kodiert. Beispiel:
  `https://pay.example.com/?ref={nummer}&amount={betrag}`. Erlaubt sind nur vollständige `https://`-Adressen ohne
  Zugangsdaten, höchstens 500 Zeichen. Welche Platzhalter dein Zahlungsdienst versteht, steht in dessen Doku.

Billbird nimmt selbst kein Geld entgegen und erfährt von der Zahlung erst über den [Bankabgleich](bank.md) bzw. die
Anbindung des Zahlungsdienstes – bis dahin bleibt die Rechnung im Portal offen. Ist weder eine IBAN noch ein
Zahlungslink vorhanden, entfällt der Abschnitt.

## Link erzeugen

1. Auf der Kunden-, Rechnungs- oder Angebotsseite *Link für den Kunden* öffnen.
2. Optional **Gültig bis** wählen (der Link gilt einschließlich dieses Tages); leer = bis zum Widerruf.
3. **Neuen Link erzeugen**: Die Adresse erscheint **einmal** zum Kopieren. Billbird speichert nur eine Prüfsumme
   (SHA-256) – den Link kann niemand später aus der Datenbank oder einem Backup ablesen. Geht er verloren, einfach
   einen neuen erzeugen.

Die Adresse beginnt mit `ERP_BASE_URL` (siehe [Konfiguration](konfiguration.md)). Ist sie nicht gesetzt, nimmt
Billbird die Adresse, unter der du es gerade aufrufst – funktioniert also nur, wenn diese auch für den Kunden
erreichbar ist.

### Link in der E-Mail: `{link}`

Steht im **Text** einer Rechnungs-, Angebots- oder Mahn-E-Mail der Platzhalter `{link}` (in den
[Vorlagen](email.md) oder beim Versand eingetippt), erzeugt Billbird beim Versand einen neuen Dokument-Link und setzt
ihn ein. Das gilt auch für den automatischen Versand wiederkehrender Rechnungen.

- Dafür muss `ERP_BASE_URL` gesetzt sein; sonst wird die E-Mail nicht verschickt und der Postausgang zeigt den Fehler.
- Scheitert der Versand, wird der gerade erzeugte Link sofort widerrufen.
- Der Link steht nicht im Postausgang (dort nur Empfänger, Betreff und Anhänge).
- Im Betreff wird `{link}` nicht ersetzt.

## Widerrufen und Übersicht

*Kunden → Kundenportal* (Adresse `/portal`) listet alle aktiven Links mit Ziel, Kunde, Ersteller, Ablaufdatum, letztem
Abruf und Zahl der Abrufe; *Auch widerrufene und abgelaufene* zeigt die übrigen. Jeder Link lässt sich dort oder auf
der Seite des Dokuments bzw. Kunden **widerrufen**; *Alle Links widerrufen* sperrt auf einen Schlag alle. Ein
widerrufener Link bleibt ungültig – es gibt kein „wieder aktivieren“.

Benutzer mit [Lesezugang](lesezugang.md) sehen die Links, können aber keine erzeugen oder widerrufen.

## Sicherheit und Datenschutz

- Ein Link enthält 32 Zufallsbytes (256 Bit). Wer ihn kennt, sieht die Dokumente – ihn also nur an den Kunden geben.
- Unbekannte, widerrufene und abgelaufene Links sehen gleich aus („Link ungültig“, HTTP 404). Nach 10 ungültigen
  Aufrufen in 15 Minuten wird die IP-Adresse für das Portal gesperrt (HTTP 429); die Anmeldung ist davon unabhängig.
- Die Portalseite setzt keine Cookies, lädt nichts von fremden Servern und verbietet Suchmaschinen die Aufnahme
  (`X-Robots-Tag: noindex`); Browser senden den Link nicht als Referrer weiter (`Referrer-Policy: no-referrer`) und
  speichern die Seite nicht zwischen (`Cache-Control: no-store`).
- Im Zugriffsprotokoll des Servers steht statt des Links nur `/p/…`.
- Jeder Download eines Dokuments steht im Änderungsprotokoll (Benutzer „portal“, mit Dokument und Nummer des Links,
  ohne IP-Adresse). Zu jedem Link zählt Billbird die Abrufe und den letzten Zeitpunkt.
- Das Portal ist eine Verarbeitung personenbezogener Daten deiner Kunden; ggf. im Verarbeitungsverzeichnis aufführen.

## Adressen

| Adresse | Inhalt |
|---|---|
| `GET /p/{token}` | Portalseite |
| `GET /p/{token}/rechnung/{id}/pdf`, `…/xml` | Rechnung als PDF bzw. E-Rechnung |
| `GET /p/{token}/rechnung/{id}/girocode` | GiroCode (PNG) einer offenen Rechnung; 404, wenn bezahlt oder ohne IBAN |
| `GET /p/{token}/angebot/{id}/pdf` | Angebot |
| `GET /p/{token}/mahnung/{id}/pdf` | Mahnschreiben |

Ein Dokument, das nicht zum Link gehört, liefert 404.

## Fehlersuche

- **„Link nicht erzeugt: Links gibt es nur für festgeschriebene Rechnungen und ausgestellte Angebote“**: zuerst
  festschreiben bzw. ausstellen.
- **„Link für {link} nicht erzeugt: für Links in E-Mails muss ERP_BASE_URL gesetzt sein“**: `ERP_BASE_URL` in der
  Konfiguration eintragen und Billbird neu starten.
- **Kunde sieht „Link ungültig“**: Link widerrufen, abgelaufen oder unvollständig kopiert (manche E-Mail-Programme
  brechen lange Zeilen um). Einen neuen Link erzeugen.
- **Kein Abschnitt *Offene Rechnungen bezahlen***: Rechnung schon bezahlt oder storniert, oder weder IBAN (beim
  Festschreiben) noch Zahlungslink vorhanden.
- **„Zahlungslink: bitte eine vollständige Adresse mit https:// angeben“**: Adresse mit `https://` beginnen, ohne
  Leerzeichen oder Anführungszeichen.
- **„Zu viele ungültige Aufrufe“**: 15 Minuten warten; danach geht es mit einem gültigen Link wieder.
