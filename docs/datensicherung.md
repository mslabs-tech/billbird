# Datensicherung

Alle Daten **und Dokumente** – festgeschriebene Rechnungs-PDFs und E-Rechnungen, hochgeladene Belege,
Verfahrensdokumentation, Änderungsprotokoll – liegen in einer einzigen Datei, `/data/erp.db` im Volume `erp-data`.
Ein Backup ist eine kompakte, gzip-gepackte Kopie davon (`.db.gz`), die auch ohne Billbird lesbar bleibt
(`gunzip` + `sqlite3`).

Nicht im Backup sind die Zugangsdaten aus den Umgebungsvariablen (Mailserver, Bankzugang, Stripe). Bewahre sie
getrennt auf, z. B. im Passwortmanager.

## In der Oberfläche

Unter *Datensicherung*:

- **Backup herunterladen** – jederzeit, auch im laufenden Betrieb.
- **Backup einspielen** – ersetzt alle Daten. Erfordert das eigene Passwort; die Datei wird vorher geprüft
  (Integrität, passende Programmversion, mindestens ein Benutzer). Der bisherige Stand wird automatisch unter
  `/data/backups/vor-wiederherstellung-….db.gz` gesichert und ist auf derselben Seite abrufbar. Backups älterer
  Versionen werden beim Einspielen auf das aktuelle Schema gebracht. Danach ist eine neue Anmeldung nötig.

## Per Kommandozeile

Zum Beispiel für einen nächtlichen Cronjob:

```bash
cd /opt/billbird    # Verzeichnis mit der docker-compose.yml
docker compose exec -T billbird billbird backup /data/backups/backup-$(date +%F).db.gz
mkdir -p backups && docker cp billbird:/data/backups/backup-$(date +%F).db.gz ./backups/

# einspielen (bisheriger Stand wird ebenfalls vorher gesichert)
docker cp ./backups/backup-2026-12-01.db.gz billbird:/data/backups/
docker compose exec billbird billbird restore /data/backups/backup-2026-12-01.db.gz
```

## Hinweise

- Für die Zwischenkopie braucht das Datenverzeichnis kurzzeitig freien Platz in Größe der Datenbank.
- Uploads sind bis 8 GB erlaubt. Ein Reverse Proxy kann weniger zulassen (nginx: `client_max_body_size`,
  Standard 1 MB); Caddy begrenzt standardmäßig nicht.
- **Außerhalb des Servers** aufbewahren, z. B. per Cronjob und `restic` oder `rclone`. Das Backup enthält
  Finanzdaten und Passwort-Hashes – verschlüsselt ablegen.
- **Aufbewahrungsfristen** (Stand 2025): Rechnungen und Buchungsbelege 8 Jahre, Bücher, Aufzeichnungen und
  Organisationsunterlagen (z. B. die Verfahrensdokumentation) 10 Jahre, Geschäftsbriefe 6 Jahre – jeweils ab Ende
  des Kalenderjahres. Backups müssen so lange lesbar bleiben. Details unter [Rechtliches](rechtliches.md).
- Ein Backup gelegentlich testweise einspielen (z. B. lokal mit `make run`), um sicherzugehen, dass es funktioniert.
