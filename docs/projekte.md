# Projekte und Zeiterfassung

Ein **Projekt** fasst einen Auftrag zusammen: erfasste Zeiten, Aufgaben, Angebote, Rechnungen und Belege. Die
Projektseite zeigt Umsatz, Kosten, Ergebnis und den Stand des Budgets. Erfasste Zeiten lassen sich mit einem Klick als
Rechnungsentwurf abrechnen.

Projekte lohnen sich vor allem, wenn du **nach Aufwand (Stunden)** abrechnest oder für einen Kunden **mehrere
Aufträge** auseinanderhalten willst. Wer nur Festpreise oder Produkte berechnet, braucht sie nicht – alles andere
funktioniert ohne Projekte genauso.

## Projekt anlegen

*Projekte → Neues Projekt*:

| Feld | Bedeutung |
|---|---|
| **Name** | Pflicht, höchstens 120 Zeichen |
| **Kunde** | optional; nötig, um Zeiten abzurechnen (der Rechnungsentwurf geht an diesen Kunden) |
| **Status** | *aktiv*, *pausiert* oder *abgeschlossen*. Die Projektliste zeigt standardmäßig aktive und pausierte Projekte; die Zeiterfassung bietet nur **aktive** an |
| **Stundensatz** | netto, für *Zeiten abrechnen* und die Schätzung „nicht abgerechnet“ |
| **Abrechnungstakt** | minutengenau oder 5, 6, 10, 15, 30, 60 Minuten. Beim Abrechnen wird **jeder Eintrag einzeln** auf den Takt aufgerundet (z. B. Takt 15: 7 min → 15 min, 16 min → 30 min) |
| **Budget** | netto in Euro, optional |
| **Stundenbudget** | in Stunden, z. B. `40` oder `12,5` (muss volle Minuten ergeben) |
| **Beschreibung** | freier Text |

Ein Projekt lässt sich nur löschen, solange es weder Zeiten noch zugeordnete Dokumente hat. Sonst auf
*abgeschlossen* setzen – es bleibt dann unter *Status: alle* sichtbar.

## Aufgaben

Auf der Projektseite unter *Aufgaben* legst du eine einfache Liste an. Aufgaben lassen sich abhaken und wieder
öffnen; offene stehen oben. Zu jeder Aufgabe zeigt die Liste die darauf erfasste Zeit. Eine Aufgabe mit Zeiten kann
nicht gelöscht, nur abgehakt werden. In der Zeiterfassung kannst du einen Eintrag einer offenen Aufgabe zuordnen.

## Zeiten erfassen

*Zeiten* (Seitenleiste) hat zwei Wege:

- **Stoppuhr**: Projekt (optional Aufgabe, Kommentar, *abrechenbar*) wählen und *Starten*. Es läuft immer höchstens
  eine Stoppuhr; startest du eine neue, wird die laufende vorher beendet. Solange sie läuft, steht in der Seitenleiste
  neben *Zeiten* ein Punkt. *Stoppen* rundet auf volle Minuten auf (mindestens 1 Minute). Datum des Eintrags ist der
  Starttag. Läuft die Stoppuhr länger als 24 Stunden (z. B. vergessen), lässt sie sich nicht mehr stoppen: Dauer im
  Eintrag von Hand eintragen oder den Eintrag löschen.
- **Nachtragen**: Projekt, Datum, Dauer und Kommentar eingeben. Die Dauer versteht `1:30` (Stunden:Minuten), `1,5`
  bzw. `1.5` (Stunden), `90 min` / `90m` und `2h`. Dezimalstunden müssen volle Minuten ergeben (`0,25` geht, `0,33`
  nicht – dann `0:20` schreiben). Ein Eintrag umfasst höchstens 24 Stunden.

**Abrechenbar** abwählen für Zeit, die du nicht berechnen willst (z. B. Kulanz, interne Arbeit) – sie zählt im
Wochenbericht und im Stundenbudget, aber nicht beim Abrechnen.

Einträge lassen sich ändern und löschen, solange sie nicht abgerechnet sind.

## Wochenbericht

Unten auf der Seite *Zeiten* steht die Kalenderwoche (ISO 8601, Montag bis Sonntag) als Tabelle: Projekte × Tage mit
Zeilen- und Tagessummen, darunter alle Einträge der Woche. Mit *Vorwoche* / *Folgewoche* blätterst du, auch über den
Jahreswechsel (z. B. liegt KW 1/2026 vom 29.12.2025 bis 04.01.2026; manche Jahre haben eine KW 53). Die Zeiten
stehen hier **wie erfasst**, ohne Abrechnungstakt. Laufende Stoppuhren zählen erst nach dem Stoppen.

## Zeiten abrechnen

Auf der Projektseite *Zeiten abrechnen* (erscheint, sobald abrechenbare Zeit offen ist):

1. Einträge auswählen (anfangs alle offenen, abrechenbaren).
2. Positionen wählen: **je Eintrag** (Datum · Aufgabe: Kommentar), **je Aufgabe** (Projekt – Aufgabe (Zeitraum);
   Einträge ohne Aufgabe als „Weitere Leistungen“) oder **eine Position** für alles.
3. *Rechnungsentwurf erstellen*.

So wird gerechnet:

- Jeder Eintrag wird auf den Abrechnungstakt aufgerundet und dann summiert.
- Die **Menge** steht in Stunden mit drei Nachkommastellen, Einheit „Std.“, kaufmännisch gerundet: 50 min = 0,833,
  20 min = 0,333, 90 min = 1,5. Der Positionsbetrag ergibt sich wie bei jeder Rechnung aus Menge × Preis
  (0,833 × 80,00 € = 66,64 €).
- **Preis** ist der Stundensatz des Projekts (netto), **Steuersatz** der Standardsatz aus den Einstellungen; als
  Kleinunternehmer wird keine Umsatzsteuer ausgewiesen.
- **Leistungszeitraum** ist der Zeitraum vom ersten bis zum letzten Eintrag (ein einzelner Tag als Leistungsdatum).
- Kunde, Zahlungsbedingungen und Erlöskategorie kommen vom Projektkunden wie bei einer neuen Rechnung.

Der Entwurf lässt sich vor dem Festschreiben wie jede Rechnung bearbeiten. Die Einträge sind ab jetzt mit ihm
verknüpft und **gesperrt** (nicht änderbar, nicht löschbar, nicht erneut abrechenbar). Werden dieselben Einträge
gleichzeitig zweimal abgerechnet, entsteht nur ein Entwurf. Wieder frei werden sie, wenn

- der Entwurf gelöscht wird, oder
- die festgeschriebene Rechnung storniert wird (die Stornorechnung gehört dann ebenfalls zum Projekt).

Beispiel (Takt 15 min, 85,00 €/h, 19 %): Einträge 50, 20 und 70 min → 60 + 30 + 75 min = 2,750 Std. =
233,75 € netto, 44,41 € USt., 278,16 € brutto.

## Dokumente zuordnen

Rechnungen, Angebote und Belege haben im Formular ein Feld **Projekt** (erscheint, sobald es ein aktives oder
pausiertes Projekt gibt). Bei festgeschriebenen Rechnungen und ausgestellten Angeboten steht es in der Seitenleiste
des Dokuments und lässt sich dort jederzeit ändern: Die Zuordnung dient nur der Übersicht, steht **nicht auf dem
Dokument** und ändert weder PDF noch E-Rechnung (GoBD).

Automatisch zugeordnet werden:

- Rechnungsentwürfe aus *Zeiten abrechnen*,
- Rechnungen aus einem Angebot (übernehmen das Projekt des Angebots),
- Stornorechnungen (übernehmen das Projekt der stornierten Rechnung).

Von der Projektseite aus legen *Neue Rechnung*, *Neues Angebot* und *Neuer Beleg* das Dokument gleich mit dem Projekt an.

## Finanzübersicht

Die Kennzahlen oben auf der Projektseite:

| Kennzahl | Berechnung |
|---|---|
| **Umsatz** | Nettosumme der festgeschriebenen Rechnungen und Stornorechnungen des Projekts (Entwürfe zählen nicht); darunter bezahlt und offen (brutto) |
| **Kosten** | Summe der zugeordneten **Ausgaben**-Belege – netto, als Kleinunternehmer brutto (ohne Vorsteuerabzug ist der Bruttobetrag die Ausgabe) |
| **Ergebnis** | Umsatz − Kosten |
| **Nicht abgerechnet** | offene, abrechenbare Zeit nach Abrechnungstakt; Wert ≈ Zeit × Stundensatz (netto, Schätzung) |
| **Budget** | Umsatz + Wert der nicht abgerechneten Zeit, im Verhältnis zum Budget in Euro |
| **Stundenbudget** | alle erfassten Zeiten (auch nicht abrechenbare, ohne Takt) im Verhältnis zum Stundenbudget |

Offene und angenommene, noch nicht berechnete Angebote stehen als Hinweis unter der Dokumentliste. Die
Projektübersicht rechnet nach **Rechnungsdatum** bzw. Belegsumme, nicht nach Zahlungsdatum wie die EÜR – sie ist eine
Auftragsübersicht, keine Gewinnermittlung. Steuerliche Angaben in Billbird sind eine Hilfe, keine Steuerberatung.

## Rechte und Datensicherung

Benutzer mit [Lesezugang](lesezugang.md) sehen Projekte, Zeiten und Wochenbericht, können aber nichts anlegen,
ändern oder die Stoppuhr bedienen. Projekte, Aufgaben und Zeiten liegen in der Datenbank und sind in jeder
[Datensicherung](datensicherung.md) enthalten.

## Fehlersuche

| Meldung | Ursache und Abhilfe |
|---|---|
| „Dem Projekt ist kein Kunde zugeordnet“ | im Projekt unter *Bearbeiten* einen Kunden wählen |
| „Bitte einen Stundensatz angeben.“ | Stundensatz im Projekt eintragen |
| „… ist schon abgerechnet (RE-…)“ | der Eintrag hängt an einer Rechnung; Entwurf löschen bzw. Rechnung stornieren, um ihn wieder freizugeben |
| „Die Stoppuhr läuft seit mehr als 24 Stunden“ | Eintrag öffnen, Dauer von Hand eintragen und speichern (beendet die Stoppuhr) oder löschen |
| „… sind keine vollen Minuten“ | Dauer als Stunden:Minuten angeben, z. B. `0:20` statt `0,33` |
| Projekt fehlt in der Zeiterfassung | nur **aktive** Projekte werden angeboten – Status prüfen |
