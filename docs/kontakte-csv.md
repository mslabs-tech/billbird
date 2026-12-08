# Kunden und Lieferanten als CSV

Unter *Kunden* bzw. *Lieferanten* öffnet **CSV-Import und -Export** beides. Export und Import verwenden dieselben
Spalten: Ein Export lässt sich unverändert wieder einlesen, etwa in eine neue Installation.

## Export

Alle Einträge einschließlich archivierter, Semikolon-getrennt, UTF-8 (mit BOM, damit Tabellenkalkulationen Umlaute
richtig zeigen). Texte, die mit `=`, `+`, `-` oder `@` beginnen, bekommen ein vorangestelltes `'`, damit sie nicht als
Formel ausgeführt werden; beim Import wird es wieder entfernt.

| Kunden | Lieferanten |
|---|---|
| Nummer, Name, Ansprechpartner, Straße, PLZ, Ort, Land, E-Mail, USt-IdNr., Leitweg-ID, Notizen, Archiviert, Zahlungsziel (Tage), Skonto (%), Skontofrist (Tage) | Nummer, Name, Ansprechpartner, Straße, PLZ, Ort, Land, E-Mail, Telefon, USt-IdNr., IBAN, Notizen, Archiviert |

- **Archiviert:** `ja` oder leer.
- **Zahlungsziel:** leer = Vorgabe aus den Einstellungen, sonst 0–365 Tage.
- **Skonto:** leer = Vorgabe, `kein` = kein Skonto, sonst Prozentsatz (z. B. `2,5`) mit Skontofrist in Tagen.

## Import

- **Spalten** werden am Namen in der ersten Zeile erkannt; Groß/klein, Leer- und Satzzeichen sind egal. Neben den
  Namen aus dem Export werden gängige Bezeichnungen verstanden, z. B. *Firma* (Name), *Strasse*, *Postleitzahl*,
  *Stadt*, *Email*, *Telefonnummer*, *Kundennummer*, *Bemerkung*. Pflicht ist nur eine Spalte **Name**. Nicht
  erkannte Spalten werden ignoriert und in der Meldung genannt.
- **Format:** Trennzeichen Semikolon, Komma oder Tab (aus der ersten Zeile erkannt); Zeichensatz UTF-8 oder
  Windows-1252 (übliche Exporte aus Tabellenkalkulationen unter Windows). Höchstens 2 MB und 5.000 Zeilen; leere
  Zeilen werden übersprungen.
- **Nummern** vergibt Billbird neu und lückenlos. Eine Nummer in der Datei dient nur dazu, schon vorhandene Einträge
  zu erkennen.
- **Dubletten** werden übersprungen und in der Meldung genannt – auch innerhalb der Datei:
  - Kunden: gleiche Billbird-Nummer, oder gleicher Name, gleiche PLZ und gleicher Ort (ohne Groß/klein).
  - Lieferanten: gleiche Billbird-Nummer, oder gleicher Name bzw. ein gleichlautender Alias (ohne Groß/klein).
  Ein erneuter Import derselben Datei legt also nichts doppelt an. Vorhandene Einträge werden nie geändert.
- **Alles oder nichts:** Ist eine Zeile ungültig, wird gar nichts importiert. Die Meldung nennt die Zeilen (wie in
  der Datei gezählt, Kopfzeile = 1) und den Grund, z. B. „Zeile 3: Name fehlt“. Geprüft werden wie bei der Eingabe von
  Hand: Name, Land als zweistelliger ISO-Code (leer = DE), E-Mail-Adresse, IBAN-Prüfziffer (Lieferanten),
  Zahlungsbedingungen (Skontofrist nicht länger als das Zahlungsziel).

Jeder Import steht mit Anzahl im Protokoll.
