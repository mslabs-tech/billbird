# Änderungsprotokoll

Alle Änderungen an Billbird, die Betreiber oder Nutzer betreffen. Versionsnummern folgen
[Semantic Versioning](https://semver.org/lang/de/): Solange sie mit `0.` beginnen, kann jede neue Minor-Version
(z. B. 0.2.0) Anpassungen nötig machen – sie stehen dann unter **Hinweise zum Update**. Patch-Versionen
(z. B. 0.1.1) enthalten nur Fehlerkorrekturen und lassen sich ohne Weiteres einspielen.

**Vor jedem Update ein Backup anlegen.** Neue Versionen ändern die Datenbank beim ersten Start (Migration); eine
ältere Version lässt sich danach nur mit dem Backup wieder einsetzen. Ablauf: [Aktualisieren](docs/installation.md#aktualisieren).

Abschnitte je Version: **Neu**, **Geändert**, **Behoben**, **Sicherheit**, **Hinweise zum Update**.

## [Unveröffentlicht]

## [0.1.2] – 2027-01-01

### Behoben

- EÜR: Bei Kleinunternehmern stehen Erlöse aus Belegen (z. B. Stripe oder App-Store) jetzt in derselben Zeile wie
  bezahlte Rechnungen: *Betriebseinnahmen als Kleinunternehmer (brutto)*. Bisher erschienen sie getrennt als
  *Umsatzerlöse (Rechnungen)*. Summen und Gewinn ändern sich nicht.
- EÜR: Der Hinweis „Ausgabe(n) ohne Belegdatei“ zählt nur noch Ausgaben, bisher auch Einnahmen.

## [0.1.1] – 2026-12-30

### Behoben

- Stripe: Billbird fragt jetzt immer dieselbe Version der Stripe-Schnittstelle ab. Bisher galt die im Stripe-Konto
  eingestellte; ab Version 2025-03-31 hätte Billbird zu Zahlungen, für die Stripe schon eine Rechnung ausgestellt
  hat, eine zweite Rechnung angelegt.

## [0.1.0] – 2026-12-09

Erste Version mit Versionsnummer und fertigem Docker-Image. Was Billbird kann und was noch fehlt, steht in der
[Funktionsübersicht](docs/funktionsuebersicht.md).

### Neu

- Rechnungen mit E-Rechnung (ZUGFeRD/Factur-X, PDF/A-3), Storno, Abschlags- und Schlussrechnungen, wiederkehrende
  Rechnungen, Rabatte, Skonto, Angebote, Mahnwesen, Forderungsausfall und Versand per E-Mail
- Belege mit Volltextsuche, Lieferanten, Bankimport (CSV, CAMT.053) und Kontoabruf per PSD2, automatischer Abgleich,
  Stripe-Anbindung
- EÜR nach Zahlungsdatum, Kleinunternehmerregelung je Zeitraum, Anlagegüter mit Abschreibung, Auswertungen,
  Steuerschätzung, Verfahrensdokumentation und Datenexport für die Betriebsprüfung
- Projekte und Zeiterfassung, Kundenportal, Lesezugang, API, CSV-Import und -Export
- Programmversion: `billbird version`, Anzeige unter **Konto**; Billbird vermerkt beim Start jede neue Version, die
  Verfahrensdokumentation nennt die eingesetzten Versionen mit Datum
- Fertiges Docker-Image für amd64 und arm64: `ghcr.io/mslabs-tech/billbird`

### Behoben

- CAMT-Import: ungültige Datumsangaben (z. B. 29.02. in einem Jahr ohne Schalttag) wurden ungeprüft übernommen; der
  Import bricht jetzt mit einer Meldung ab

### Hinweise zum Update

- Wer Billbird bisher selbst aus dem Quelltext gebaut hat: `docker-compose.yml` lädt jetzt das fertige Image statt
  zu bauen. Nach `git pull` genügt `docker compose up -d` (mit Caddy zusätzlich `-f docker-compose.caddy.yml`). Das
  Datenvolume bleibt unverändert. Weiter selbst bauen: `docker-compose.build.yml`, siehe
  [Aktualisieren](docs/installation.md#aktualisieren).
- Die Verfahrensdokumentation nennt jetzt die Programmversion. Beim nächsten Speichern entsteht deshalb eine neue
  Fassung, auch wenn sich die eigenen Angaben nicht geändert haben.
