# E-Mail-Versand

Billbird verschickt Rechnungen mit PDF und E-Rechnung (XML) im Anhang (bei abgerechneten Zeiten zusätzlich den
[Stundennachweis](projekte.md#stundennachweis)) über deinen eigenen SMTP-Server bzw. dein
E-Mail-Postfach. Zugangsdaten stehen nur in Umgebungsvariablen, nicht in der Datenbank – z. B. in einer `.env`
neben `docker-compose.yml`:

```
ERP_SMTP_HOST=smtp.example.de
ERP_SMTP_USER=rechnung@firma.example
ERP_SMTP_PASSWORD=…
ERP_SMTP_FROM=rechnung@firma.example
```

| Variable | Bedeutung |
|---|---|
| `ERP_SMTP_HOST` | SMTP-Server deines Mailanbieters |
| `ERP_SMTP_PORT` | Standard 587 (bei `tls` 465) |
| `ERP_SMTP_MODE` | `starttls` (Standard), `tls` oder `none` (nur lokales Relay ohne Verschlüsselung) |
| `ERP_SMTP_USER` / `ERP_SMTP_PASSWORD` | Anmeldung; alternativ `ERP_SMTP_PASSWORD_FILE` (Docker-Secret) |
| `ERP_SMTP_FROM` | Absenderadresse |
| `ERP_SMTP_FROM_NAME` | optional, sonst Firmenname |

Unter **Einstellungen → E-Mail**:

- **Betreff und Text** der Rechnungs-E-Mail. Platzhalter: `{nummer}`, `{betrag}` (brutto), `{faellig}`, `{bezahlt}`,
  `{datum}` (Rechnungsdatum), `{firma}`, `{kunde}`, `{ansprechpartner}`, `{skonto}` (Skontohinweis wie auf der
  Rechnung, leer ohne Skonto – siehe [Skonto](skonto.md)). Nur im Text: `{link}` setzt beim Versand einen neuen,
  geheimen Link zum Dokument im [Kundenportal](kundenportal.md#link-in-der-e-mail-link) ein (braucht `ERP_BASE_URL`;
  gilt auch für Angebote und Mahnungen).
- **Kopie jeder versendeten Rechnung** in Blindkopie an die E-Mail-Adresse der Firma (gilt auch für Angebote und
  Mahnungen).
- **Testmail** an eine beliebige Adresse.

Antworten der Kunden gehen an die E-Mail-Adresse der Firma (Reply-To).

## Wann verschickt wird

- von Hand: Rechnung, Angebot oder Mahnung öffnen → *Per E-Mail versenden* (Empfänger und Text lassen sich vorher
  ändern, siehe [Empfänger](#empfänger))
- automatisch bei **wiederkehrenden Rechnungen** mit „automatisch versenden“
- automatisch bei Rechnungen aus einer **Bankregel** mit „automatisch per E-Mail senden“ ([Bankumsätze](bank.md#regeln-für-zahlungseingänge))
- automatisch bei Rechnungen aus **Stripe**, wenn unter *Stripe → Einstellungen* eingeschaltet

Jeder Versand und jeder Fehlversuch steht im Versandprotokoll des Dokuments und im [Postausgang](#postausgang);
versendete Dokumente sind markiert. Geht ein automatischer Versand (Bankregel, wiederkehrende Rechnung) nicht,
erscheint die Rechnung unter [Hinweise](hinweise.md#nicht-automatisch-versendet) in der Übersicht, bis sie versendet ist.

## Empfänger

Im Versandformular:

| Feld | Bedeutung |
|---|---|
| An | Pflicht; vorbelegt mit der E-Mail-Adresse des Kunden. Mehrere Adressen mit Komma oder Semikolon trennen. |
| Cc | optional, sichtbare Kopie (z. B. die Buchhaltung des Kunden); vorbelegt mit den [Ansprechpartnern](ansprechpartner.md) des Kunden, die eine Kopie erhalten, die übrigen per Klick |
| Bcc | optional, Blindkopie: steht nicht in der Nachricht, andere Empfänger sehen sie nicht |

Höchstens 20 Empfänger zusammen; jede Adresse bekommt die Nachricht nur einmal. Ist eine Adresse ungültig, wird
nichts versendet. Automatische Versände gehen nur an die Adresse des Kunden (plus die Kopie an dich, falls eingestellt).

## Postausgang

Unter **Postausgang** (Menü *Verkauf*) stehen alle per E-Mail versendeten Rechnungen, Mahnungen und Angebote,
neueste zuerst – mit Zeitpunkt, Dokument (Link), Kunde, Empfängern (An, Cc, Bcc), Betreff, Anhängen, Ergebnis und
Benutzer (bei Läufen im Hintergrund „automatik“). Reiter: *Alle*, *Rechnungen*, *Mahnungen*, *Angebote*,
*Fehlgeschlagen*; dazu Suche (Empfänger, Betreff, Nummer, Kunde) und Jahr. Angezeigt werden höchstens 500 Einträge.

Das Protokoll ist unveränderlich und Teil der Nachvollziehbarkeit (GoBD). Einträge von vor Einführung des
Postausgangs unterscheiden nicht zwischen Rechnung und Mahnung („Rechnung/Mahnung“), Angebote wurden damals nur im
Änderungsprotokoll vermerkt.

## Zustellbarkeit

SPF und DKIM für die Absenderdomain beim Mailanbieter einrichten, sonst landen Rechnungen im Spam. Die
Absenderadresse sollte zur Domain des SMTP-Servers passen.
