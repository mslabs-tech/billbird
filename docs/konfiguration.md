# Konfiguration (Umgebungsvariablen)

Alles, was nicht in der Oberfläche eingestellt wird, kommt aus Umgebungsvariablen – in Docker am einfachsten
über `docker-compose.yml` bzw. eine `.env`-Datei daneben. **Zugangsdaten** (Passwörter, Schlüssel) stehen nur hier,
nie in der Datenbank; sie sind deshalb auch nicht im Backup. Für Geheimnisse gibt es jeweils eine `…_FILE`-Variante,
die den Wert aus einer Datei liest (z. B. ein Docker-Secret).

Billbird liest die `.env` nicht selbst. Docker Compose setzt ihre Werte nur dort ein, wo `docker-compose.yml` sie
mit `${NAME:-}` anfordert; die mitgelieferte Datei tut das für alle Variablen aus `.env.example`. Eine Variable, die
nur in der `.env` steht, aber nicht in `docker-compose.yml`, kommt im Container nicht an. Nach Änderungen an der
`.env` den Container mit `docker compose up -d` neu erstellen.

`make run` (lokal ohne Docker) liest eine vorhandene `.env` selbst: jede Zeile `NAME=Wert` wird übernommen, Leer- und
Kommentarzeilen sowie die nur für Docker gedachten `COMPOSE_…`, `BILLBIRD_DOMAIN` und `BILLBIRD_VERSION` nicht. Anführungszeichen werden
nicht entfernt, also Werte ohne Anführungszeichen eintragen (Leerzeichen sind erlaubt). Schon gesetzte Variablen
gehen vor (z. B. `ERP_STRIPE_KEY=rk_test_… make run`); `ERP_DATA_DIR=./data` und `ERP_INSECURE_COOKIES=1` gelten
immer. Nach Änderungen an der `.env` Billbird neu starten.

Firmendaten, Nummernkreise, Steuersätze, E-Mail-Texte, Kategorien, Regeln und die Verfahrensdokumentation stehen
dagegen in der Datenbank und werden in der Oberfläche gepflegt.

Nach jeder Änderung den Container neu starten: `docker compose up -d`.

## Server

| Variable | Standard | Bedeutung |
|---|---|---|
| `ERP_ADDR` | `:8080` | Adresse, auf der Billbird lauscht |
| `ERP_DATA_DIR` | `./data` (im Container `/data`) | Verzeichnis der Datenbank `erp.db` und der Sicherungen |
| `ERP_BASE_URL` | – | öffentliche Adresse, z. B. `https://billbird.example.de`. Nötig für die Rückleitung der Bank, die Anzeige der Webhook-Adresse und für `{link}` in E-Mails ([Kundenportal](kundenportal.md)) |
| `ERP_TRUST_PROXY` | aus | `1` = IP-Adresse aus `X-Forwarded-For` des Reverse Proxys nehmen (für Sperre nach Fehlversuchen und Protokoll). Nur setzen, wenn Billbird ausschließlich über den Proxy erreichbar ist |
| `ERP_INSECURE_COOKIES` | aus | `1` = Anmeldung ohne HTTPS erlauben. **Nur zum lokalen Ausprobieren** |
| `ERP_SESSION_HOURS` | `12` | Dauer einer Anmeldung in Stunden |
| `ERP_ISSUER` | `Billbird` | Name in der Authenticator-App bei der Zwei-Faktor-Anmeldung |
| `BILLBIRD_VERSION` | Version aus `docker-compose.yml` | nur für Docker Compose: Version des fertigen Images `ghcr.io/mslabs-tech/billbird`, z. B. `0.1.0`; festhalten, um bei `git pull` nicht automatisch zu aktualisieren ([Versionen](installation.md#versionen)) |
| `BILLBIRD_DOMAIN` | – | nur für `docker-compose.caddy.yml`: die Domain (ohne `https://`), für die Caddy das HTTPS-Zertifikat holt ([Einrichtung](einrichtung.md)) |
| `COMPOSE_FILE` | – | Docker Compose selbst, nicht Billbird: z. B. `docker-compose.yml:docker-compose.caddy.yml`, damit `docker compose` ohne `-f` den Caddy mitnimmt |
| `TZ` | – | Zeitzone des Containers; `Europe/Berlin` empfohlen. Rechnungs- und Zahlungsdaten rechnet Billbird unabhängig davon in deutscher Zeit |

## Erster Benutzer und Kommandozeile

| Variable | Bedeutung |
|---|---|
| `ERP_ADMIN_USER`, `ERP_ADMIN_PASSWORD` | legt beim ersten Start einen Benutzer an, solange noch keiner existiert. Danach das Passwort wieder aus der Konfiguration entfernen. Besser: `billbird user add <name>` (siehe [Installation](installation.md)) |
| `ERP_PASSWORD` | Passwort für `billbird user add` / `billbird user passwd` ohne Nachfrage (für Skripte) |

## E-Mail-Versand

Siehe [E-Mail-Versand](email.md).

| Variable | Standard | Bedeutung |
|---|---|---|
| `ERP_SMTP_HOST` | – | SMTP-Server; leer = kein Versand |
| `ERP_SMTP_PORT` | 587 (bei `tls` 465) | Port |
| `ERP_SMTP_MODE` | `starttls` | `starttls`, `tls` oder `none` (nur für ein lokales Relay) |
| `ERP_SMTP_USER` | – | Benutzername |
| `ERP_SMTP_PASSWORD` / `ERP_SMTP_PASSWORD_FILE` | – | Passwort bzw. Datei mit dem Passwort |
| `ERP_SMTP_FROM` | – | Absenderadresse; leer = kein Versand |
| `ERP_SMTP_FROM_NAME` | Firmenname | Absendername |

## Automatischer Kontoabruf

Siehe [Bankumsätze](bank.md).

| Variable | Standard | Bedeutung |
|---|---|---|
| `ERP_EB_APP_ID` | – | Application ID bei Enable Banking |
| `ERP_EB_KEY_FILE` | – | Pfad zum privaten Schlüssel (`.pem`) der Anwendung |
| `ERP_BANK_SYNC_HOURS` | `8` | Abstand der automatischen Abrufe in Stunden |

## Stripe

Siehe [Stripe](stripe.md).

| Variable | Standard | Bedeutung |
|---|---|---|
| `ERP_STRIPE_KEY` / `ERP_STRIPE_KEY_FILE` | – | eingeschränkter Schlüssel (`rk_…`) bzw. Datei damit; leer = keine Stripe-Anbindung |
| `ERP_STRIPE_SYNC_HOURS` | `6` | Abstand der automatischen Abrufe in Stunden |
| `ERP_STRIPE_WEBHOOK_SECRET` / `ERP_STRIPE_WEBHOOK_SECRET_FILE` | – | Signaturgeheimnis (`whsec_…`) des Webhook-Endpunkts; leer = Webhook aus (Antwort `404`) |

## Nur für die Entwicklung

| Variable | Bedeutung |
|---|---|
| `ERP_SAMPLE_DIR` | Tests in `internal/invoice` schreiben eine Beispielrechnung (`sample.pdf`, `sample.xml`) in dieses Verzeichnis |
