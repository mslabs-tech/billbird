# CLAUDE.md

Selbst gehostete Rechnungsstellung für kleine Firmen. Go 1.26, SQLite (modernc, ohne cgo), serverseitige
`html/template`-Seiten, ein Docker-Container. Überblick in `README.md`, Handbuch in `docs/` (Übersicht `docs/README.md`).

## Befehle

```bash
make test   # go vet ./... && go test ./...  (web_test.go = Ende-zu-Ende über HTTP)
make run    # lokal auf :8080, ERP_INSECURE_COOKIES=1
ERP_SAMPLE_DIR=/tmp go test ./internal/invoice/   # schreibt sample.pdf/sample.xml zum Ansehen
```

## Grundsatz: Korrektheit, Tests, Sicherheit, Recht

Es geht um Geld und Steuern – Fehler sind nicht erlaubt. Für jede Änderung gilt:

- **Korrektheit ist garantiert, nicht vermutet.** Beträge, Steuern, Rundungen, Nummernkreise, Zahlungszuordnung, EÜR und
  Auswertungen müssen nachweislich stimmen. Im Zweifel nachrechnen und mit festen Erwartungswerten testen (Centbeträge
  ausrechnen und hart in den Test schreiben, nicht dieselbe Formel wie der Code verwenden).
- **Alles ist durch sinnvolle Tests abgedeckt**: neue Funktionen und jede Fehlerbehebung mit Test (bei Fehlern zuerst ein
  Test, der den Fehler zeigt). Grenzfälle gehören dazu: negative Beträge/Storno, Rundung auf halbe Cent, Jahres- und
  Monatswechsel, Schaltjahr, leere Daten, Kleinunternehmer an/aus, doppelte Importe, gleichzeitige Anfragen.
  `make test` muss vor jedem Commit grün sein.
- **Sicherheit ohne Abstriche**: Login und CSRF auf jeder Seite, Eingaben prüfen, keine Daten von außen laden,
  keine Geheimnisse in Datenbank oder Logs, Rechteprüfung auch für API-Routen. Sicherheitsrelevante Änderungen testen
  (z. B. Zugriff ohne Login, falsches CSRF-Token).
- **Dokumentation gehört zur Änderung** (im selben Commit): Was Nutzer oder Betreiber betrifft, steht im Handbuch
  `docs/` – Einrichtung, Ablauf, Fehlersuche; Schnittstellen nach außen (API, Webhook) vollständig mit Feldern,
  Ereignissen und Antwortcodes; jede Umgebungsvariable in `docs/konfiguration.md` (`cmd/billbird/docs_test.go` prüft das
  und alle Links). Die Doku beschreibt das tatsächliche Verhalten – nach dem Schreiben gegen den Code prüfen.
  README bleibt kurz und verweist ins Handbuch. Regeln im Detail: `docs/entwicklung.md`.
- **Änderungsprotokoll** (`CHANGELOG.md`, im selben Commit): Alles, was Betreiber oder Nutzer merken, unter
  „Unveröffentlicht“ eintragen (Neu/Geändert/Behoben/Sicherheit, ggf. Hinweise zum Update). Releases nur über ein
  Tag `vX.Y.Z` nach dem Ablauf in `docs/entwicklung.md#releases`.
- **Funktionsübersicht immer aktuell halten** (`docs/funktionsuebersicht.md`, im selben Commit): Sie ist die
  vollständige Liste dessen, was umgesetzt ist und was noch fehlt (Stand ✅/🟡/❌/➖, Wichtigkeit, Aufwand, Notiz).
  Jede neue oder geänderte Funktion dort eintragen bzw. den Stand anpassen; Teilumsetzungen als 🟡 mit dem, was
  fehlt; neu erkannte Lücken als ❌ aufnehmen; die „Empfohlene Reihenfolge“ und das Datum „Stand“ mitpflegen.
- **Geltendes Recht beachten** (Stand prüfen, nicht raten): Pflichtangaben auf Rechnungen (§ 14 UStG), Kleinunternehmer
  (§ 19 UStG), E-Rechnung (EN 16931), GoBD (Unveränderbarkeit, Nachvollziehbarkeit, Aufbewahrung), Zufluss-/Abflussprinzip
  (§ 11 EStG) in der EÜR, DSGVO. Steuerliche Hinweise in der Oberfläche immer als Hilfe kennzeichnen, nicht als Beratung.

## Allgemein nutzbar, nicht maßgeschneidert

Billbird entsteht im Alltag eines konkreten Unternehmens (eigene Bank, eigene Website mit Stripe-Zahlungen), soll aber
für **jede** kleine Firma funktionieren. **Das Repo ist öffentlich.** Deshalb:

- **Keine persönlichen oder firmenspezifischen Angaben im Repo**: keine eigenen Namen, Firmen, Projekte, Domains, Konten,
  Hoster oder Zugangsdaten – weder in Code, Standardwerten, Platzhaltern, Doku noch in Commits. Testdaten sind erfunden.
- **Alles Individuelle gehört in die Datenbank** (Einstellungen, Kategorien, Regeln, Verfahrensdokumentation …) oder in
  Umgebungsvariablen – nicht in den Code.
- **Anbindungen generisch bauen**: z. B. Stripe für jedes Stripe-Konto, Banken über CSV/CAMT/PSD2 für jede Bank, die API
  für jedes andere Programm. Kein Sonderfall für ein bestimmtes eigenes Projekt.
- Konkrete Banken oder Dienste dürfen als **unterstützte bzw. getestete Formate** genannt werden (z. B. „getestet mit
  einem echten FYRST-CSV-Export“), aber nicht als Voreinstellung oder einzig vorgesehener Weg.

## Öffentliches Repo: keine Leaks

Jeder Commit gilt als veröffentlicht – Code, Doku, Testdaten, Commit-Messages und die gesamte Git-Historie. Was einmal
gepusht ist, lässt sich nicht zuverlässig zurückholen (Forks, Caches); ein geleaktes Geheimnis muss sofort ersetzt werden.

- **Vor jedem Commit den Diff prüfen** auf Geheimnisse und persönliche Daten: Tokens, API-Schlüssel, Passwörter,
  private Schlüssel/Zertifikate, Webhook-Secrets, echte E-Mail-Adressen, IBANs, Steuer- oder USt-IdNr., Kunden- und
  Lieferantennamen, Adressen, lokale Pfade mit Benutzernamen.
- **Keine echten Exporte als Testdaten** (Bank-CSV/CAMT, Stripe, Belege, Datenbanken, Backups). Nur erfundene Daten;
  Formate echter Exporte nachbauen statt Dateien einzuchecken.
- **Beispielwerte erkennbar erfunden**: `example.com`/`example.org`, Muster-IBANs aus der Doku der Banken bzw.
  Prüfziffer-gültige Fantasie-IBANs, Platzhalter wie `sk_test_…` ohne echten Inhalt.
- Lokale Dateien mit Daten oder Geheimnissen (`.env*`, Datenbanken, Backups, Schlüssel `*.pem`/`*.key`) sind in
  `.gitignore` ausgeschlossen; neue Arten solcher Dateien dort ergänzen, bevor sie entstehen.
- Fehlermeldungen, Logs und Doku dürfen keine Geheimnisse enthalten oder zeigen, wie man an sie herankommt.

## Regeln, die nicht verletzt werden dürfen

- **Geld nur als Ganzzahl**: Cent (`int64`), Mengen in Tausendsteln, Steuersätze in Basispunkten (19 % = 1900).
  Rechnen und Parsen über `internal/money`, nie `float64`.
- **Festgeschriebene Rechnungen sind unveränderlich** (GoBD). Trigger in `internal/store/store.go` erzwingen das; nur
  `status` und `paid_at` dürfen sich noch ändern. Neue Spalten in `invoices` in den Trigger `invoices_immutable` aufnehmen.
  Korrekturen nur über `Store.Cancel` (Stornorechnung). Ausnahme mit Absicht: `invoices.category` steht nicht im Trigger
  (reine Auswertung, ändert weder Beleg noch PDF/XML).
- **Rechnungsnummern** werden nur in `finalizeTx` innerhalb der Transaktion vergeben (lückenlos). PDF und XML werden
  dabei einmal erzeugt und gespeichert, später nie neu gerendert.
- **Schemaänderungen** nur als neuer Eintrag am Ende von `migrations` (store.go), bestehende nie ändern.
- **Sicherheit**: jedes Formular braucht `<input type="hidden" name="csrf" value="{{$.CSRF}}">`; die CSP erlaubt kein
  Inline-JS/-CSS, also JS nur in `internal/web/static/app.js`, Styles nur in `app.css`. Neue Seiten über `page(...)` in
  `server.go` registrieren (Login- und CSRF-Prüfung), API-Routen über `s.api(...)`.
- **Bankbuchungen nie doppelt**: Import nur über `Store.ImportTransactions` (Schlüssel je Quelle in `bank_tx_keys`,
  Abgleich zwischen Quellen in `findSameTx`). Neue Quellen brauchen ein eigenes Schlüsselpräfix in `bank.KeySource`.
- **Alle Daten und Dokumente gehören in die SQLite-Datenbank** (keine Dateien daneben), sonst fehlen sie im Backup
  (`internal/store/backup.go`: `VACUUM INTO` + gzip, Einspielen über die SQLite-Backup-API mit anschließender Migration).
- **Nur lokale Assets** (Datenschutz): Schriften, CSS, JS und Icons liegen in `internal/web/static` und werden vom eigenen
  Server geladen – nie von CDNs oder Font-Diensten. Neue Icons in die Sprite-Datei `static/icons.svg` aufnehmen;
  `assets_test.go` prüft beides.
- Zugangsdaten (SMTP, Enable-Banking-Schlüssel) nur über Umgebungsvariablen/Dateien, nie in der Datenbank.
- **Kategorien**: feste EÜR-Positionen (`store.Positions`), darauf eigene Kategorien in der Tabelle `categories`
  (`categories.go`). Lernen aus früheren Buchungen in `learn.go`; automatisch verbucht wird nur bei `Suggestion.Confident`.
- **Auswertungen** (`store/reports.go`, `web/reports.go`) rechnen wie die EÜR nach Zahlungsdatum. Diagramme sind
  serverseitiges SVG aus `web/charts.go`; Farben nur über die `--viz-*`-Variablen in `app.css` (auf Farbfehlsichtigkeit
  geprüft), jede Grafik braucht eine Tabellenansicht oder beschriftete Werte.
- Gemeinsame Template-Bausteine liegen in `templates/_partials.html` (Dateien mit `_` werden in jede Seite geladen).
- Oberfläche und Meldungen auf Deutsch.
- **Stripe** (`web/stripe.go`): nur lesend; jede Bewegung genau einmal (`stripe_tx`), Gebührenbeleg immer aus der
  Summe neu berechnen, Auszahlungen sind Geldtransit (nie Einnahme), von Stripe ausgestellte Rechnungen nie doppelt
  als Billbird-Rechnung. Unklares auf die Prüfliste statt raten. Der Webhook (`/stripe/webhook`, ohne Sitzung) prüft nur
  die Signatur und stößt einen Abruf an – seinen Inhalt nie verwenden.
- **Verfahrensdokumentation** (`internal/procdoc`): Generator und Mustertexte allgemein im Code, individuelle Angaben nur
  in der Datenbank (`procdoc_versions`, unveränderlich). Aussagen im Text müssen dem tatsächlichen Verhalten entsprechen.
- Commit-Messages auf Englisch.
- Keine Namen anderer Produkte oder Anbieter als Vorbild/Vergleich nennen (Code, Doku, Commits) – das Projekt soll
  ggf. Open Source werden.
