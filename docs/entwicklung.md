# Entwicklung

Go 1.26, SQLite (modernc, ohne cgo), serverseitige `html/template`-Seiten, ein Docker-Container.
Die Regeln für Beiträge (Geld als Ganzzahl, Unveränderbarkeit, Sicherheit, Allgemeingültigkeit) stehen in
[`CLAUDE.md`](../CLAUDE.md) und gelten für alle Änderungen.

## Befehle

```bash
make run          # lokal auf :8080, Anmeldung ohne HTTPS, Daten in ./data, liest .env
make test         # go vet + alle Tests (inkl. Ende-zu-Ende über HTTP)
go test -race ./...                                    # zusätzlich auf Datenrennen prüfen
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
