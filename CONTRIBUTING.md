# Mitmachen

Danke, dass du Billbird verbessern willst! Fehlerberichte, Vorschläge und Pull Requests sind willkommen.

- **Fehler und Vorschläge** als [Issue](https://github.com/mslabs-tech/billbird/issues/new/choose) – mit den Vorlagen.
  Issues sind öffentlich: bitte nur erfundene Daten, nie echte Kontoauszüge, Rechnungen oder Datenbanken.
- **Sicherheitslücken** nicht öffentlich, sondern vertraulich melden: [SECURITY.md](SECURITY.md).
- **Code**: Vor dem ersten Pull Request bitte [docs/entwicklung.md](docs/entwicklung.md) lesen; die verbindlichen
  Regeln stehen in [CLAUDE.md](CLAUDE.md). Das Wichtigste:
  - Es geht um Geld und Steuern: Geld nur als Ganzzahl, festgeschriebene Rechnungen bleiben unverändert,
    jede Änderung kommt mit Tests (feste, von Hand ausgerechnete Erwartungswerte).
  - Doku (`docs/`), Funktionsübersicht und `CHANGELOG.md` („Unveröffentlicht“) im selben Pull Request anpassen.
  - Oberfläche und Doku auf Deutsch, Commit-Messages auf Englisch.
  - Allgemein nutzbar: nichts, was nur für eine bestimmte Firma, Bank oder Website passt.
- `make test` muss grün sein; die Pipeline auf GitHub prüft zusätzlich Formatierung, Datenrennen, bekannte
  Schwachstellen und den Docker-Build.

Mit einem Beitrag stimmst du zu, dass er unter der [AGPL-3.0](LICENSE) veröffentlicht wird.
