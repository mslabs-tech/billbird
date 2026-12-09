## Was und warum

<!-- Kurz beschreiben, was sich ändert und warum. Bezug auf ein Issue: „Fixes #123“. -->

## Checkliste

Regeln im Detail: [docs/entwicklung.md](https://github.com/mslabs-tech/billbird/blob/main/docs/entwicklung.md) und [CLAUDE.md](https://github.com/mslabs-tech/billbird/blob/main/CLAUDE.md).

- [ ] `make test` ist grün; neue Funktionen und Fehlerbehebungen haben Tests mit festen, von Hand ausgerechneten Erwartungswerten
- [ ] Geld nur als Ganzzahl (`internal/money`), kein `float64`; festgeschriebene Rechnungen bleiben unverändert
- [ ] Schemaänderungen nur als neue Migration am Ende von `migrations`
- [ ] Neue Seiten/Formulare mit Login- und CSRF-Prüfung; kein Inline-JS/-CSS; keine Inhalte von fremden Servern
- [ ] Handbuch in `docs/` und `docs/funktionsuebersicht.md` im selben Pull Request angepasst
- [ ] `CHANGELOG.md` unter „Unveröffentlicht“ ergänzt (alles, was Betreiber oder Nutzer merken; mit Hinweisen zum Update, falls nötig)
- [ ] Keine echten Daten oder Geheimnisse im Diff (Namen, Adressen, IBANs, Steuernummern, Exporte, Schlüssel)
