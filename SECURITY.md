# Sicherheit

Billbird verwaltet Rechnungen, Kundendaten und Kontoumsätze. Sicherheitslücken nehmen wir ernst.

## Lücke melden

**Bitte keine öffentlichen Issues, Diskussionen oder Pull Requests für Sicherheitslücken.**

Melde sie vertraulich über GitHub: Reiter **Security** → **Report a vulnerability**
(<https://github.com/mslabs-tech/billbird/security/advisories/new>). Hilfreich sind:

- betroffene Funktion bzw. Route und Version (Commit),
- Schritte zum Nachstellen oder ein Beispiel – nur mit erfundenen Daten,
- welche Auswirkungen du siehst (z. B. Zugriff ohne Anmeldung, fremde Daten lesen, Beträge verändern).

Wir bestätigen den Eingang in der Regel innerhalb einer Woche, stimmen die Einschätzung mit dir ab und
veröffentlichen eine Korrektur, bevor Einzelheiten bekannt gemacht werden. Auf Wunsch nennen wir dich im
Sicherheitshinweis.

## Unterstützte Versionen

Sicherheitskorrekturen erscheinen als neue Version für die jeweils neueste Minor-Version (z. B. 0.1.1 für 0.1.x),
mit Hinweis im [Änderungsprotokoll](CHANGELOG.md) unter **Sicherheit**. Bitte immer die neueste Version betreiben
([Aktualisieren](docs/installation.md#aktualisieren)); ältere Versionen erhalten keine Korrekturen.

## Was dazugehört

Besonders wichtig sind alles, was Anmeldung, Zwei-Faktor-Anmeldung, CSRF-Schutz, Rechte (Lesezugang, API-Token),
das Kundenportal, den Stripe-Webhook, Backups oder die Unveränderbarkeit festgeschriebener Rechnungen umgeht.

Nicht dazu gehören Schwächen, die nur bei einem Betrieb entgegen dem Handbuch entstehen (z. B. ohne HTTPS oder mit
`ERP_INSECURE_COOKIES=1` im Internet), und Berichte automatischer Scanner ohne nachvollziehbare Auswirkung.

## Für Betreiber

Hinweise zum sicheren Betrieb (HTTPS, Zugangsdaten nur über Umgebungsvariablen, Backups) stehen in
[Einrichtung](docs/einrichtung.md), [Konfiguration](docs/konfiguration.md) und [Datensicherung](docs/datensicherung.md).
