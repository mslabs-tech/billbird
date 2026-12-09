# Entwicklung

Go 1.26, SQLite (modernc, ohne cgo), serverseitige `html/template`-Seiten, ein Docker-Container.
Die Regeln für Beiträge (Geld als Ganzzahl, Unveränderbarkeit, Sicherheit, Allgemeingültigkeit) stehen in
[`CLAUDE.md`](../CLAUDE.md) und gelten für alle Änderungen.

## Befehle

```bash
make run          # lokal auf :8080, Anmeldung ohne HTTPS, Daten in ./data, liest .env
make test         # go vet + alle Tests (inkl. Ende-zu-Ende über HTTP)
go test -race ./...                                    # zusätzlich auf Datenrennen prüfen
go test -run='^$' -fuzz=FuzzParse -fuzztime=2m ./internal/bank/   # ein Fuzz-Test gezielt (je Aufruf genau einer)
go test -coverpkg=./internal/... -coverprofile=c.out ./... && go tool cover -func=c.out | tail -1
ERP_SAMPLE_DIR=/tmp go test ./internal/invoice/        # schreibt sample.pdf/sample.xml zum Ansehen
```

## Struktur

| Paket | Inhalt |
|---|---|
| `cmd/billbird` | Start, Konfiguration aus Umgebungsvariablen, Kommandozeile |
| `internal/money` | Cent-Arithmetik, Parsen, Rundung, Netto/Brutto |
| `internal/store` | SQLite, Migrationen, Trigger, alle Daten (Rechnungen, Belege, Bank, EÜR, Auswertungen, Stripe) |
| `internal/invoice` | PDF und E-Rechnung (CII) erzeugen |
| `internal/einvoice` | eingehende E-Rechnungen lesen (CII, UBL, PDF mit XML) |
| `internal/bank` | CSV- und CAMT-Import |
| `internal/psd2` | Kontoabruf über Enable Banking |
| `internal/stripe` | Stripe-API (nur lesend), Webhook-Signatur |
| `internal/procdoc` | Verfahrensdokumentation (Generator, PDF) |
| `internal/gobd` | Datenexport für die Betriebsprüfung (CSV, index.xml, DTD) |
| `internal/mail` | SMTP-Versand |
| `internal/auth` | Argon2id, TOTP |
| `internal/web` | Seiten, API, Templates, Hintergrundjobs |

## Tests

Erwartungswerte werden von Hand ausgerechnet und fest in den Test geschrieben – nie mit derselben Formel wie der
Code. Abgedeckt sind u. a. Rechnungssummen und Rundung je Steuersatz, Brutto- und Nettopreise, Storno und
Erstattung, lückenlose Nummern (auch parallel und über den Jahreswechsel), Unveränderbarkeit, EÜR (Regel- und
Kleinunternehmer, Bewirtung, Anlagegüter, 10-Tage-Regel), Auswertungen, Pflichtangaben im PDF, E-Rechnung
gegengelesen mit dem eigenen Parser, Bankimport, Stripe (mit nachgebautem Stripe-Server), sowie Sicherheit
(Login auf jeder Seite, CSRF/Herkunft, Sperre nach Fehlversuchen, TOTP, API-Token, Webhook-Signatur).

**Fuzz-Tests** (`fuzz_test.go`) prüfen Eigenschaften, die für jede Eingabe gelten müssen, statt einzelner Beispiele:

| Paket | Fuzz-Test | Geprüft |
|---|---|---|
| `internal/money` | `FuzzParse` | alle Zahlenparser: kein Absturz, Ergebnis höchstens ±10¹⁸, eigene Ausgaben (`Format`, `Input`, `Plain`) werden genau zurückgelesen |
| | `FuzzTotals`, `FuzzTotalsGross` | Rechnungssummen netto/brutto innerhalb der Grenzen von `store.Invoice.Validate`: Summen der Gruppen, Steuer und Rabatt auf ½ Cent genau, Netto + Steuer = Brutto, Kleinunternehmer ohne Steuer, Storno exakt negativ |
| | `FuzzNetFromGross`, `FuzzMulDiv` | Rückrechnung brutto → netto höchstens 1 Cent daneben; `MulDiv` rundet wie `RoundDiv` |
| `internal/bank` | `FuzzParse` | CSV/CAMT: Fehler oder gültige Buchungen (echtes Datum, Währung, normalisierte IBAN), eindeutige und beim erneuten Einlesen gleiche Schlüssel |
| `internal/textextract` | `FuzzText` | beliebige PDF/XML: kein Absturz, kein Hängenbleiben, gültiges UTF-8, höchstens `MaxRunes` Zeichen |

Die Startwerte laufen bei jedem `make test` mit; gezielt gefuzzt wird von Hand (oben). Findet Go einen Fehler, legt
es die Eingabe unter `testdata/fuzz/<Name>/` ab: diese Datei wird mit der Korrektur eingecheckt und läuft dann immer
mit. Startwerte und gefundene Eingaben müssen erfunden sein (öffentliches Repo, keine echten Exporte). Ein Fund wird
zusätzlich als gewöhnlicher Test mit festen Erwartungswerten festgehalten (Beispiel: `TestParseCAMTBadDateFails`).

## Pipeline und GitHub

Die Pipeline `.github/workflows/test.yml` läuft bei jedem Push auf `main`, bei jedem Pull Request, wöchentlich und
auf Knopfdruck. Sie prüft:

| Schritt | Befehl |
|---|---|
| Formatierung | `gofmt -l .` muss leer sein |
| Statische Prüfung | `go vet ./...` |
| Tests mit Race-Detektor (inkl. Startwerte der Fuzz-Tests) | `go test -race -count=1 ./...` |
| bekannte Schwachstellen in Go und den Abhängigkeiten | `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` |
| Docker-Build (ohne Veröffentlichung) | `docker build .` |

Die Pipeline nimmt immer den neuesten Patch von Go 1.26 – wie das Docker-Basisimage `golang:1.26-alpine`, mit dem
Betreiber Billbird bauen. `go.mod` nennt nur die Mindestversion. Beim Wechsel auf eine neue Go-Version
(z. B. 1.27) beides zusammen anpassen: `go-version` in `.github/workflows/test.yml` und das Basisimage im `Dockerfile`.
Der wöchentliche Lauf findet neue Schwachstellen auch ohne Änderung am Code. Dependabot
(`.github/dependabot.yml`) schlägt wöchentlich Updates für Go-Module, das Docker-Basisimage und die Actions als
Pull Request vor; die Pipeline prüft jeden davon.

Weitere Dateien für GitHub: Vorlagen für Fehler, Bank-Import und Vorschläge (`.github/ISSUE_TEMPLATE/`, mit dem
Hinweis, nur erfundene Daten anzuhängen), Checkliste für Pull Requests (`.github/pull_request_template.md`),
[`SECURITY.md`](../SECURITY.md) (vertrauliche Meldung von Sicherheitslücken) und
[`CONTRIBUTING.md`](../CONTRIBUTING.md).

Einstellungen im Repository, die nicht in Dateien stehen (einige gibt es nur für öffentliche Repositories):
unter *Settings → Security and quality* „Private vulnerability reporting“ (sonst führt der Link in `SECURITY.md`
ins Leere), Secret Scanning mit Push Protection und Dependabot-Warnungen einschalten; unter *Settings → Rules* für
`main` eine Regel anlegen, die die Pipeline („Tests“) vor dem Zusammenführen verlangt.

## Dokumentation

Jede Änderung, die Nutzer oder Betreiber betrifft, wird im selben Commit dokumentiert:

- **Handbuch** in `docs/` (eine Datei je Thema, Übersicht in [`docs/README.md`](README.md)). Neue Funktionen
  bekommen einen Abschnitt im passenden Thema oder eine eigene Seite mit Eintrag in der Übersicht.
- **Umgebungsvariablen** in [`docs/konfiguration.md`](konfiguration.md). `cmd/billbird/docs_test.go` prüft, dass jede
  in `cmd/billbird` gelesene Variable dort steht.
- **Schnittstellen nach außen** (API, Webhook) vollständig: Felder, Antwortcodes, Fehlerfälle.
- **Kurze Hilfe in der Oberfläche** an der Stelle, wo sie gebraucht wird; die Details stehen im Handbuch.
- Aussagen in der Doku müssen dem tatsächlichen Verhalten entsprechen. Steuerliche Hinweise als Hilfe kennzeichnen.
- Das README bleibt kurz: Überblick, Schnellstart, Verweise ins Handbuch.
- **Funktionsübersicht** ([`docs/funktionsuebersicht.md`](funktionsuebersicht.md)): vollständige Liste, was umgesetzt
  ist und was fehlt. Bei jeder neuen oder geänderten Funktion den Stand anpassen, neu erkannte Lücken aufnehmen.
