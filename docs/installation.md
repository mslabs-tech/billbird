# Installation und Betrieb

## Installieren

Die vollständige Anleitung für einen Server – Subdomain anlegen, Docker, HTTPS-Zertifikat mit dem mitgelieferten
Caddy oder einem vorhandenen nginx/Apache, Prüfen, Fehlersuche – steht unter
**[Einrichtung auf einem Server](einrichtung.md)**. Kurzfassung:

```bash
git clone https://github.com/mslabs-tech/billbird.git billbird && cd billbird
cp .env.example .env          # ERP_BASE_URL und BILLBIRD_DOMAIN eintragen
docker compose -f docker-compose.yml -f docker-compose.caddy.yml up -d   # mit automatischem HTTPS
docker compose exec billbird billbird user add admin       # Passwort wird abgefragt (mindestens 12 Zeichen)
```

Der Container lauscht nur auf `127.0.0.1:8080`. Nach außen geht es **ausschließlich über HTTPS** über einen
Reverse Proxy. Ohne HTTPS funktioniert die Anmeldung nicht, weil die Cookies `Secure` sind.

## Erste Schritte

1. Anmelden und unter **Konto → Zwei-Faktor-Anmeldung** TOTP einrichten.
2. **Einstellungen** ausfüllen: Firma und Anschrift (Reiter *Firma*), Steuernummer bzw. USt-IdNr. und Kleinunternehmer
   ja/nein (*Steuer*), *Bankverbindung*, Nummernkreis (*Rechnungen*). Ohne diese Angaben lässt sich keine Rechnung
   festschreiben. Optional ein [Logo](#logo) hochladen.
3. Optional: [E-Mail-Versand](email.md), [Kontoabruf](bank.md), [Stripe](stripe.md).
4. Die [Verfahrensdokumentation](rechtliches.md#verfahrensdokumentation) ausfüllen.
5. Die [Datensicherung](datensicherung.md) einrichten.

Alle Umgebungsvariablen: [Konfiguration](konfiguration.md).

## Einstellungen

Die Einstellungen sind in Reiter aufgeteilt:

| Reiter | Inhalt |
|---|---|
| Firma | Name, Anschrift, Kontakt (die E-Mail-Adresse ist auch die Antwortadresse), [Logo](#logo) |
| Steuer | Steuernummer, USt-IdNr., Handelsregister, Kleinunternehmer (mit Datum des Wechsels, siehe [Rechtliches](rechtliches.md#kleinunternehmer--19-ustg)), Standard-Steuersatz, Vorgabe für [Steuerbefreiungen](rechtliches.md) |
| Bankverbindung | IBAN, BIC, Bank; optional Zahlungslink für das [Kundenportal](kundenportal.md#bezahlen) |
| Rechnungen | Nummernkreise (Rechnung, Kunde, Lieferant), Zahlungsbedingungen mit [Skonto](skonto.md), Texte auf der Rechnung, weitere [Textvorlagen](gestaltung.md#textvorlagen) |
| E-Mail | Betreff und Text der Rechnungs-E-Mail, Kopie an sich selbst, Mailserver-Status und Testmail ([E-Mail](email.md)) |
| Angebote | Nummer, Gültigkeit, Texte und E-Mail ([Angebote](angebote.md)) |
| Mahnwesen | Fristen, Gebühren, Texte und E-Mail ([Mahnwesen](mahnwesen.md)) |
| Gestaltung | Inhaltsblöcke, Briefpapier und Schrift der Dokumente, eigene Felder und Textvorlagen ([Gestaltung](gestaltung.md)) |
| Buchhaltung | automatisches Verbuchen nach gelernten Mustern, Kategorien, Verfahrensdokumentation, Änderungsprotokoll, [Datenexport für die Betriebsprüfung](betriebspruefung.md) |

Alle Reiter gehören zu einem Formular: **Einstellungen speichern** in der Leiste am unteren Rand speichert alles auf
einmal, auch Änderungen in anderen Reitern. Ungespeicherte Änderungen zeigt die Leiste an, und beim Verlassen der
Seite fragt der Browser nach. Nach dem Speichern bleibt der Reiter geöffnet. Fehlt ein Pflichtfeld in einem anderen
Reiter, wechselt die Seite dorthin. Logo, Briefpapier, Schriftdateien und Testmail sind davon getrennt und wirken sofort.

Änderungen gelten nur für künftige Dokumente; festgeschriebene Rechnungen behalten die Angaben von damals.

## Logo

Unter **Einstellungen → Firma → Logo** ein Bild hochladen (PNG – auch mit transparentem Hintergrund –, JPEG oder GIF, höchstens
2 MB, mindestens 16 × 16 und höchstens 4000 × 4000 Pixel). Es erscheint oben links im Briefkopf von Rechnungen,
Stornorechnungen, Angeboten und Mahnungen, skaliert auf höchstens 60 mm Breite und 24 mm Höhe bei gleichem
Seitenverhältnis; Firmenname und Anschrift stehen weiter rechts. Für scharfen Druck reichen etwa 600 Pixel Breite.

- Das Bild wird beim Hochladen geprüft und in ein einfaches PNG umgewandelt; Metadaten wie Kamera- oder
  Standortangaben werden dabei entfernt. SVG wird nicht angenommen.
- Es liegt in der Datenbank und ist damit im [Backup](datensicherung.md).
- Ersetzen oder Entfernen wirkt nur auf künftige Dokumente. Festgeschriebene Rechnungen, ausgestellte Angebote und
  Mahnungen behalten ihr gespeichertes PDF – mit dem Logo von damals.

## Reverse Proxy

Beispiele für Caddy, nginx und Apache, die Einschränkung auf das eigene Netz (mit den Pfaden, die von außen erreichbar
bleiben müssen) und die Fehlersuche stehen unter [Einrichtung auf einem Server](einrichtung.md#4-starten-mit-https).
`ERP_TRUST_PROXY=1` (in `docker-compose.yml` voreingestellt) sorgt dafür, dass Billbird die echte IP-Adresse aus dem
Proxy nimmt.

## Kommandozeile

Im Container aufrufen mit `docker compose exec billbird billbird <befehl>`:

| Befehl | Wirkung |
|---|---|
| `serve` | Server starten (Standard im Container) |
| `user add <name>` | Benutzer mit vollem Zugriff anlegen (Passwort wird abgefragt oder aus `ERP_PASSWORD`) |
| `user add <name> --nur-lesen` | Benutzer mit [Lesezugang](lesezugang.md) anlegen, z. B. für die Steuerberatung |
| `user rolle <name> voll\|lesen` | Rolle ändern; gilt sofort, auch für angemeldete Sitzungen. Mindestens ein Benutzer behält vollen Zugriff |
| `user list` | Benutzer mit Rolle und Zwei-Faktor-Status |
| `user passwd <name>` | Passwort setzen; meldet alle Sitzungen ab |
| `user reset-2fa <name>` | Zwei-Faktor-Anmeldung entfernen (z. B. Telefon verloren) |
| `backup <datei.db.gz>` | Backup schreiben, siehe [Datensicherung](datensicherung.md) |
| `restore <datei.db.gz>` | Backup einspielen |
| `healthcheck` | prüft, ob der Server antwortet (für den Docker-Healthcheck) |
| `version` | Programmversion anzeigen (auch unter **Konto** in der Oberfläche) |

## Versionen

Billbird hat Versionsnummern nach dem Muster `0.1.0`. Jede Version gibt es als fertiges Docker-Image
`ghcr.io/mslabs-tech/billbird:<version>` für amd64 und arm64, mit Herkunftsnachweis von GitHub. Was sich je Version
ändert und was beim Update zu beachten ist, steht im [Änderungsprotokoll](../CHANGELOG.md); neue Versionen erscheinen
unter *Releases* auf GitHub (Benachrichtigung: *Watch → Custom → Releases*). Billbird selbst fragt nicht nach
Updates – es lädt keine Daten von fremden Servern.

Die laufende Version zeigen **Konto** und `docker compose exec billbird billbird version`. Beim Start vermerkt
Billbird jede neue Version mit Datum; die [Verfahrensdokumentation](rechtliches.md#verfahrensdokumentation) führt sie
auf.

`docker-compose.yml` lädt standardmäßig die Version, die zum ausgecheckten Stand gehört – nach `git pull` also die
neueste. Um bei einer Version zu bleiben, sie in der `.env` festhalten (siehe [Konfiguration](konfiguration.md)):

```bash
BILLBIRD_VERSION=0.1.0
```

## Aktualisieren

1. Im [Änderungsprotokoll](../CHANGELOG.md) die **Hinweise zum Update** aller Versionen seit der laufenden lesen.
2. Backup anlegen, neuen Stand holen und neu starten:

```bash
docker compose exec billbird billbird backup /data/backups/vor-update-$(date +%F).db.gz
git pull                          # bzw. BILLBIRD_VERSION in der .env anheben
docker compose pull
docker compose up -d              # mit Caddy: dieselben -f-Angaben wie beim Start (oder COMPOSE_FILE in der .env)
docker compose exec billbird billbird version
```

Änderungen am Datenbankschema werden beim Start automatisch nachgezogen. Festgeschriebene Rechnungen, PDFs und
E-Rechnungen bleiben dabei unverändert. Eine ältere Version lässt sich danach nicht mehr mit derselben Datenbank
starten – zurück geht es nur mit dem Backup von vor dem Update ([Datensicherung](datensicherung.md)).

**Selbst bauen statt das fertige Image laden** (z. B. mit eigenen Änderungen): `docker-compose.build.yml` dazunehmen.
Die Version heißt dann `dev`.

```bash
docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build
```

**Vor Version 0.1.0 wurde immer selbst gebaut** (`up -d --build`). Mit dem ersten `git pull` danach lädt
`docker compose up -d` das fertige Image; das Datenvolume bleibt dasselbe.

**Von einer Version vor der Umbenennung in Billbird:** Dienst und Container heißen jetzt `billbird` statt `erp`
bzw. `my-erp`, das Programm im Container `billbird`. Datenbankdatei (`erp.db`), Volume (`erp-data`) und die
Umgebungsvariablen (`ERP_…`) heißen unverändert. Beim Aktualisieren `docker compose up -d --remove-orphans`
verwenden, damit der alte Container entfernt wird, und das Verzeichnis mit der `docker-compose.yml` nicht umbenennen –
Docker Compose leitet den Namen des Volumes davon ab. Sitzungen und API-Schlüssel bleiben gültig.

## Lokal ausprobieren

```bash
make run          # http://localhost:8080, Anmeldung ohne HTTPS erlaubt, Daten in ./data, liest .env
ERP_INSECURE_COOKIES=1 go run ./cmd/billbird user add test
```

## Protokolle

Billbird schreibt strukturierte Logs auf die Standardausgabe (`docker compose logs billbird`): jede Anfrage mit Pfad,
Status und IP, Abrufe von Bank und Stripe, Fehler. Passwörter, Schlüssel und Token erscheinen dort nicht.
Was in den Daten geändert wurde (wer, wann, was), steht im **Änderungsprotokoll** in der Oberfläche.
