# Lesezugang (z. B. für die Steuerberatung)

Ein Benutzer mit **Lesezugang** kann in Billbird alles ansehen, Dokumente herunterladen und exportieren, aber nichts
anlegen, ändern, versenden oder löschen. Das eignet sich für die Steuerberatung oder für die Prüferin bzw. den Prüfer
bei einer Außenprüfung (unmittelbarer Datenzugriff, § 147 Abs. 6 AO).

## Einrichten

Benutzer werden auf der Kommandozeile verwaltet (siehe [Installation](installation.md#kommandozeile)):

```bash
docker compose exec billbird billbird user add steuerberatung --nur-lesen   # Passwort wird abgefragt
docker compose exec billbird billbird user list                             # Name, Rolle, 2FA
docker compose exec billbird billbird user rolle steuerberatung voll        # Rolle ändern (voll | lesen)
```

- Die Rolle wird bei jeder Anfrage neu gelesen: Eine Änderung gilt sofort, auch für bereits angemeldete Sitzungen.
- Mindestens ein Benutzer muss vollen Zugriff behalten; der letzte kann nicht zum Leser werden.
- Den Zugang beenden: `billbird user passwd <name>` setzt ein neues Passwort und meldet alle Sitzungen ab.
- Die Person sollte unter *Konto* die Zwei-Faktor-Anmeldung einrichten – das darf sie, ebenso ihr Passwort ändern.

## Was ein Leser darf

| Darf | Darf nicht |
|---|---|
| alle Listen, Rechnungen, Angebote, Mahnungen, Belege, Bankumsätze, Auswertungen, EÜR, Einstellungen ansehen | etwas anlegen, ändern, festschreiben, stornieren, versenden oder löschen |
| PDFs, E-Rechnungen und Belegdateien herunterladen | Bankumsätze importieren oder abrufen, Stripe abrufen |
| CSV-Exporte, EÜR als CSV, [Datenexport für die Betriebsprüfung](betriebspruefung.md) | API-Token erzeugen oder löschen |
| Verfahrensdokumentation und Änderungsprotokoll ansehen | die Seite **Datensicherung** öffnen und Backups herunterladen oder einspielen – ein Backup enthält Passwort-Hashes und Zwei-Faktor-Schlüssel aller Benutzer |
| eigenes Passwort ändern, Zwei-Faktor-Anmeldung einrichten, abmelden | die Bankanbindung einrichten |

In der Oberfläche steht oben der Hinweis „Lesezugang“; Schaltflächen zum Ändern sind ausgeblendet und Eingabefelder
gesperrt. Maßgeblich ist aber die Prüfung auf dem Server: Jede Anfrage, die etwas ändern würde, beantwortet Billbird
für einen Leser mit **403** („Nur Lesezugriff“) – auch für Seiten, die später hinzukommen.

Im Änderungsprotokoll stehen die Anmeldungen und der Datenexport für die Betriebsprüfung mit dem Benutzernamen des
Lesers; einzelne Ansichten und Downloads protokolliert Billbird nicht.

## Fehlersuche

- **„Nur Lesezugriff: Dieses Benutzerkonto darf nichts ändern.“**: Das Konto hat die Rolle „lesen“. Bei Bedarf mit
  `billbird user rolle <name> voll` ändern.
- **„mindestens ein Benutzer muss vollen Zugriff behalten“**: zuerst einem anderen Benutzer vollen Zugriff geben.
