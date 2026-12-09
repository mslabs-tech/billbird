<p align="center">
  <img src="internal/web/static/logo.svg" alt="" width="88">
</p>

<h1 align="center">Billbird</h1>

<p align="center">
  <strong>Rechnungen, Belege, Bank und EÜR – selbst gehostet, schlank und GoBD-konform.</strong><br>
  Für kleine Firmen, Selbstständige und Freiberufler in Deutschland.
</p>

<p align="center">
  <a href="docs/einrichtung.md">Einrichtung</a> ·
  <a href="docs/README.md">Handbuch</a> ·
  <a href="docs/funktionsuebersicht.md">Funktionsübersicht</a> ·
  <a href="docs/entwicklung.md">Entwicklung</a>
</p>

---

Billbird erledigt den kaufmännischen Alltag einer kleinen Firma an einem Ort: Angebote und Rechnungen schreiben
(auch als E-Rechnung), Zahlungen vom Konto abgleichen, Belege ablegen, mahnen und am Jahresende die
Einnahmenüberschussrechnung ausgeben. Es läuft als **ein Docker-Container** auf deinem eigenen Server, speichert alles
in **einer SQLite-Datei** und spricht nur mit Diensten, die du selbst einrichtest.

## Warum Billbird?

- **Deine Daten bleiben bei dir.** Kein Abo, keine Cloud, kein Tracking. Schriften, Icons und Skripte kommen vom
  eigenen Server; ein Backup ist eine einzige Datei.
- **Für deutsches Recht gebaut.** Pflichtangaben nach § 14 UStG, Kleinunternehmer nach § 19 UStG, E-Rechnung nach
  EN 16931 (ZUGFeRD/Factur-X), lückenlose Nummern, unveränderliche Rechnungen nach GoBD, EÜR nach Zahlungsdatum.
- **Rechnet auf den Cent.** Beträge nur als Ganzzahlen, Rundung je Steuersatz, jede Berechnung mit festen
  Erwartungswerten getestet.
- **Schlank.** Ein Go-Programm, Image ca. 30 MB, im Betrieb meist unter 50 MB Arbeitsspeicher. Läuft auf dem
  kleinsten VPS.
- **Sicher von Haus aus.** Zwei-Faktor-Anmeldung, Sperre nach Fehlversuchen, strikte Content-Security-Policy,
  Container ohne root und schreibgeschützt.

## Funktionen

**Verkauf**
- Rechnungen von Entwurf bis Festschreiben, Storno per Stornorechnung, PDF nach DIN 5008 mit GiroCode
- **E-Rechnung** ZUGFeRD 2 / Factur-X (PDF/A-3 mit eingebettetem XML) – und eingehende E-Rechnungen lesen
- [Angebote](docs/angebote.md), wiederkehrende Rechnungen mit automatischem Versand,
  [Artikelstamm](docs/artikel.md), [Rabatte](docs/rabatte.md), [Skonto](docs/skonto.md)
- [Mahnwesen](docs/mahnwesen.md) von der Zahlungserinnerung bis zur 3. Mahnung, Teilzahlungen,
  [Forderungsausfall](docs/forderungsausfall.md)
- [Versand per E-Mail](docs/email.md) mit Postausgang, Cc/Bcc und Versandprotokoll

**Bank und Belege**
- [Kontoabruf](docs/bank.md) per PSD2 oder Import von CSV und CAMT.053 – ohne doppelte Buchungen
- Zahlungseingänge werden Rechnungen automatisch zugeordnet; Billbird lernt aus deinen Zuordnungen
- Belege mit PDF oder Foto, [Lieferanten](docs/lieferanten.md), Regeln für wiederkehrende Buchungen
- [Stripe](docs/stripe.md): Zahlungen, Gebühren, Erstattungen und Auszahlungen landen richtig verbucht

**Buchhaltung und Auswertung**
- **EÜR** nach Zufluss- und Abflussprinzip, mit Prüfliste und 10-Tage-Regel
- [Anlagegüter](docs/anlagen.md) mit Abschreibung und Sammelposten
- Auswertungen mit Vorjahresvergleich, [Steuerschätzung](docs/steuerschaetzung.md) für die Rücklage
- [Verfahrensdokumentation](docs/rechtliches.md#verfahrensdokumentation) nach GoBD, aus deinen Angaben erzeugt
- [Datenexport für die Betriebsprüfung](docs/betriebspruefung.md) mit index.xml nach dem Beschreibungsstandard

**Zusammenarbeit**
- [Lesezugang](docs/lesezugang.md) für die Steuerberatung
- [Kundenportal](docs/kundenportal.md): Kunden holen ihre Rechnungen über einen geheimen, widerrufbaren Link
- [API](docs/api.md), um Rechnungen aus Shop oder Website anzulegen
- [CSV-Import und -Export](docs/kontakte-csv.md) für Kunden, Lieferanten, Artikel, Rechnungen und Belege

Was fertig ist und was noch fehlt, steht ehrlich in der [Funktionsübersicht](docs/funktionsuebersicht.md).

## Schnellstart

Du brauchst einen Server mit Docker und eine Subdomain, z. B. `billbird.example.de`, deren DNS-Eintrag auf den Server
zeigt. Billbird bringt Caddy mit, der das HTTPS-Zertifikat von Let's Encrypt selbst holt:

```bash
git clone https://github.com/mslabs-tech/billbird.git billbird && cd billbird
cp .env.example .env           # ERP_BASE_URL und BILLBIRD_DOMAIN eintragen
docker compose -f docker-compose.yml -f docker-compose.caddy.yml up -d
docker compose exec billbird billbird user add admin
```

`docker compose` lädt das fertige Image `ghcr.io/mslabs-tech/billbird` in der Version, die zum ausgecheckten Stand
gehört. Was sich je Version ändert, steht im [Änderungsprotokoll](CHANGELOG.md).

Dann `https://billbird.example.de` öffnen, anmelden und die Zwei-Faktor-Anmeldung einrichten.

Läuft auf dem Server schon ein Webserver (nginx, Apache, Caddy), trägst du Billbird dort als weitere Seite ein. Die
ganze Einrichtung mit DNS, Firewall, Zertifikat und Fehlersuche: **[Einrichtung auf einem Server](docs/einrichtung.md)**.

**Nur ausprobieren** (lokal, ohne HTTPS, mit Go 1.26):

```bash
make run                                              # http://localhost:8080
ERP_INSECURE_COOKIES=1 go run ./cmd/billbird user add test
```

## Technik

| | |
|---|---|
| Sprache | Go, ein statisches Binary ohne cgo |
| Datenbank | SQLite in einer Datei – Daten, PDFs und Belege inklusive |
| Oberfläche | serverseitig erzeugte Seiten, wenig JavaScript, Diagramme als SVG |
| Betrieb | Docker-Image auf Distroless-Basis, Healthcheck, Backup im laufenden Betrieb |
| Tests | `make test` – Einheiten- und Ende-zu-Ende-Tests, auch für Sicherheit (Login, CSRF, Rechte) auf allen Routen |

## Mitmachen

Fehler und Vorschläge sind willkommen. Bevor du Code beiträgst, lies bitte [Entwicklung](docs/entwicklung.md) – vor
allem die Regeln: Geld nur als Ganzzahl, festgeschriebene Rechnungen bleiben unveränderlich, jede Änderung kommt mit
Tests und Doku. `make test` muss grün sein. Mehr in [CONTRIBUTING.md](CONTRIBUTING.md); Sicherheitslücken bitte
vertraulich melden, siehe [SECURITY.md](SECURITY.md).

## Hinweis

Billbird ersetzt keine Steuerberatung. Steuerliche und rechtliche Hinweise in der Oberfläche und im Handbuch sind
eine Hilfe nach bestem Wissen, aber keine Beratung. Für die Richtigkeit deiner Buchhaltung bleibst du selbst
verantwortlich.

## Lizenz

Billbird ist freie Software unter der [GNU Affero General Public License 3.0](LICENSE) (AGPL-3.0). Du darfst es
nutzen, verändern und weitergeben. Wer eine veränderte Fassung anderen als Dienst über das Netz anbietet, muss ihnen
auch den Quelltext dieser Fassung zugänglich machen.

## Fremde Bestandteile

Alles wird mit dem Programm ausgeliefert, nichts von fremden Servern geladen:

- Schriften [Plus Jakarta Sans](https://github.com/tokotype/PlusJakartaSans) und
  [Fraunces](https://github.com/undercasetype/Fraunces), SIL Open Font License 1.1 (`internal/web/static/fonts/`)
- Icons [Lucide](https://lucide.dev), ISC-Lizenz (`internal/web/static/icons.svg`, Lizenz in `icons-LICENSE.txt`)
- DTD des Beschreibungsstandards für die Datenträgerüberlassung (`internal/gobd/gdpdu-01-09-2004.dtd`), unverändert
