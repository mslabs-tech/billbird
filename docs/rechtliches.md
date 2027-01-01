# Rechtliches

Welche Vorschriften Billbird wie umsetzt – und was du selbst prüfen musst. Stand der Rechtslage: 2025/2026.

> Diese Seite ist eine Hilfe, keine Steuer- oder Rechtsberatung. Bitte im Zweifel mit dem Steuerberater abstimmen.

## Rechnungen

### Pflichtangaben (§ 14 Abs. 4 UStG)

Das Layout enthält: Name und Anschrift beider Seiten, Steuernummer oder USt-IdNr., Rechnungsdatum, fortlaufende
Rechnungsnummer, Menge und Art der Leistung, Leistungszeitpunkt bzw. -zeitraum, Entgelt nach Steuersätzen,
Steuersatz und Steuerbetrag bzw. den Hinweis auf die Steuerbefreiung als Kleinunternehmer.

Ohne vollständige Firmendaten lässt sich keine Rechnung festschreiben. Bei Rechnungen über **250 € brutto** ist
die vollständige Anschrift des Empfängers Pflicht; darunter reicht als **Kleinbetragsrechnung** (§ 33 UStDV) der
Name.

Steuerfreie Umsätze im Inland (§ 4 UStG) und der Nullsteuersatz sind abgedeckt, siehe unten. Noch **nicht**
abgedeckt sind Reverse Charge (§ 13b UStG), innergemeinschaftliche Lieferungen und Ausfuhren. Solche Rechnungen
bitte mit dem Steuerberater abstimmen.

### Steuerfreie Umsätze (§ 4 UStG) und Nullsteuersatz

Wer nicht Kleinunternehmer ist und Positionen mit **0 % Umsatzsteuer** abrechnet, muss auf der Rechnung auf den
Grund hinweisen (§ 14 Abs. 4 Satz 1 Nr. 8 UStG). Billbird verlangt deshalb beim Festschreiben einen Grund, sobald
eine Position 0 % hat; ohne ihn lässt sich die Rechnung nicht festschreiben (es wird keine Nummer verbraucht).

- **Grund wählen** im Rechnungsentwurf unter *Steuerbefreiung*. Zur Auswahl stehen häufige Fälle: § 4 Nr. 8
  (Finanzumsätze), Nr. 11 (Versicherungsvertreter und -makler), Nr. 12 (Vermietung von Grundstücken), Nr. 14 Buchst. a
  (Heilbehandlung), Nr. 16 (Betreuung und Pflege), Nr. 20 (kulturelle Leistungen), Nr. 21 (Schul- und
  Bildungsleistungen), Nr. 22 (Vorträge und Kurse gemeinnütziger Einrichtungen), der **Nullsteuersatz** nach § 12
  Abs. 3 UStG (z. B. Photovoltaikanlagen) und *anderer Grund* mit eigenem Text.
- **Hinweistext:** Die Auswahl schlägt einen Text vor (z. B. „Steuerfreie Heilbehandlung nach § 4 Nr. 14 Buchst. a
  UStG.“); er lässt sich anpassen, höchstens 300 Zeichen. Er steht auf dem PDF unter den Summen.
- **Vorgabe:** Wer (fast) nur steuerfrei abrechnet, legt Grund und Text unter *Einstellungen → Steuer* fest; neue
  Rechnungen – auch aus Angeboten, Vorlagen, Bankbuchungen und der API – übernehmen sie. Rechnungen ohne
  0-%-Position erhalten keinen Hinweis, auch wenn eine Vorgabe gesetzt ist.
- Gemischte Rechnungen (steuerpflichtige und steuerfreie Positionen) sind möglich; der Hinweis gilt für alle
  Positionen mit 0 %. Kopien und Stornorechnungen übernehmen den Hinweis der Vorlage bzw. der stornierten Rechnung.
- **E-Rechnung:** Steuerfreie Positionen erhalten die Steuerkategorie **E** mit dem Hinweistext als Befreiungsgrund
  (BT-120), der Nullsteuersatz die Kategorie **Z** ohne Befreiungsgrund. Der Hinweis steht zusätzlich als Bemerkung
  im Dokumentkopf.
- Ob eine Befreiung zutrifft (bei Nr. 20 und Nr. 21 z. B. oft nur mit Bescheinigung der zuständigen Landesbehörde),
  prüft Billbird nicht. Die Neufassung von § 4 Nr. 21 seit 2025 ist umstritten – im Zweifel die Steuerberatung
  fragen.

### Kleinunternehmer (§ 19 UStG)

In den Einstellungen umschaltbar. Rechnungen enthalten dann keine Umsatzsteuer, aber den Hinweis auf die
Steuerbefreiung. Die Auswertungen zeigen die Umsatzgrenzen mit Hochrechnung; gezählt wird der vereinnahmte
Gesamtumsatz ohne Umsatzsteuer. Der Status wird beim Festschreiben in der Rechnung gespeichert; ein späterer Wechsel
ändert alte Rechnungen nicht.

**Wechsel mit Datum.** Der Status gilt je Zeitraum: zum Jahreswechsel, wenn im Vorjahr die Grenze von 25.000 €
überschritten wurde, oder mitten im Jahr beim Überschreiten von 100.000 €. In den Einstellungen (Reiter *Steuer*)
das Häkchen setzen bzw. entfernen und unter **Wechsel gilt ab** den ersten Tag mit dem neuen Status eintragen (leer =
ab heute). Ein Wechsel in der Zukunft greift erst an dem Tag – bis dahin entstehen Rechnungen noch mit dem
bisherigen Status. Auch ein früherer Wechsel lässt sich so nachtragen: Ist noch keiner eingetragen, gilt ab dem Datum
die Auswahl und davor das Gegenteil. Die Zeiträume stehen darunter in einer Tabelle; korrigieren lässt sich nur der
letzte Wechsel (**Letzten Wechsel löschen**, danach neu eintragen). Ohne eingetragenen Wechsel gilt die Einstellung
für alle Zeiträume.

Was jeweils zählt:

| Vorgang | Status |
|---|---|
| Zahlung auf eine Rechnung | wie die Rechnung gestellt wurde (Kennzeichen beim Festschreiben) |
| Beleg (Ausgabe, sonstige Einnahme) | am Belegdatum: als Kleinunternehmer brutto ohne Vorsteuer, sonst netto mit Vorsteuer |
| Anlagegut | am Tag der Anschaffung: Anschaffungskosten brutto bzw. netto, für die ganze Abschreibung |
| Beleg aus Bankregel oder Stripe | am Buchungstag (Aufteilung in Netto und Steuer) |

Eine Ersteinrichtung ohne festgeschriebene Rechnungen und Belege ändert die Einstellung einfach, ohne Wechsel.
Die rechtliche Beurteilung, ab wann die Regelung gilt, nimmt Billbird nicht ab – Hilfe, keine Steuerberatung.

### Netto- und Bruttopreise

Standard sind Nettopreise; die Steuer wird je Steuersatz auf die Summe gerechnet und kaufmännisch gerundet. Mit
**Bruttopreisen** (je Rechnung wählbar) ist der Bruttobetrag fest und die Steuer wird je Satz herausgerechnet.
Beide Varianten ergeben eine gültige E-Rechnung nach EN 16931.

### Unveränderbarkeit und Storno

Festgeschriebene Rechnungen sind unveränderlich; das erzwingt die Datenbank selbst, nicht nur die Oberfläche.
Änderbar bleiben nur der Zahlungsstatus und die Kategorie (Auswertung). PDF und E-Rechnung werden beim Festschreiben
einmal erzeugt und gespeichert, nie neu gerendert. Rechnungsnummern werden lückenlos vergeben, auch bei
gleichzeitigen Anfragen und über den Jahreswechsel.

Korrigiert wird nur über eine **Stornorechnung** mit eigener Nummer und Verweis auf die ursprüngliche Rechnung.

### Storno und Erstattung

Wird eine schon bezahlte Rechnung storniert, zählt in der EÜR das Geld, das tatsächlich zurückfließt, und zwar am
Tag der Erstattung (§ 11 Abs. 2 EStG). Bis das Erstattungsdatum eingetragen ist, bleibt die Stornorechnung offen und
die EÜR weist darauf hin. Bei Stripe trägt Billbird den Tag der Erstattung selbst ein.

### E-Rechnung

- **Empfangen** müssen alle Unternehmen seit 2025. Billbird liest E-Rechnungen (XRechnung, ZUGFeRD) beim Hochladen
  von Belegen.
- **Ausstellen** ist ab 2027 Pflicht bei mehr als 800.000 € Vorjahresumsatz, ab 2028 für alle Unternehmen
  (Rechnungen an andere Unternehmen; Kleinbetragsrechnungen und Kleinunternehmer sind ausgenommen).
- Jede festgeschriebene Rechnung ist eine **E-Rechnung im Format ZUGFeRD 2 / Factur-X, Profil EN 16931**: ein
  PDF/A-3b mit dem XML (UN/CEFACT CII nach EN 16931) als eingebetteter Datei `factur-x.xml`. Das PDF enthält die
  vorgeschriebenen XMP-Metadaten (PDF/A-Kennung, Factur-X-Erweiterungsschema mit Dokumenttyp, Dateiname, Version
  und Profil), ein sRGB-Ausgabeprofil, eingebettete Schriften und eine Dokument-ID. Das XML liegt zusätzlich als
  eigene Datei bei (Download und E-Mail-Anhang). Rechtlich maßgeblich ist das XML.
- Zahlungserinnerungen und Mahnungen sind ebenfalls PDF/A-3b (ohne Anhang).
- Rechnungen, die **vor** dieser Umstellung festgeschrieben wurden, bleiben unverändert (GoBD): Ihr PDF enthält das
  XML, ist aber kein formal gültiges PDF/A-3. Das XML selbst ist auch dort eine gültige E-Rechnung.
- **Selbst prüfen:** Billbird prüft den Aufbau in automatischen Tests (Querverweise, Datenströme, Metadaten,
  Anhang, Schriften). Eine vollständige Prüfung gegen die Normen macht ein PDF/A-Validator, z. B. der frei
  verfügbare veraPDF (`verapdf --flavour 3b rechnung.pdf`), das XML prüft ein EN-16931-Validator (Schematron).
  Wer Rechnungen an Behörden schickt, sollte das einmal mit einer Beispielrechnung tun.

## GoBD

| Anforderung | Umsetzung |
|---|---|
| Unveränderbarkeit | festgeschriebene Rechnungen und Fassungen der Verfahrensdokumentation sind in der Datenbank gesperrt |
| Nachvollziehbarkeit | Änderungsprotokoll: wer hat wann was angelegt, geändert, festgeschrieben, versendet, abgerufen |
| Vollständigkeit | lückenlose Rechnungsnummern; Bankumsätze nie doppelt; jede Stripe-Bewegung genau einmal |
| Belege | hochgeladene Belege werden in der Datenbank gespeichert. Belege können geändert werden, Änderungen stehen im Protokoll |
| Aufbewahrung | alles in einer Datenbankdatei, Backup mit einem Klick, lesbar auch ohne Billbird |
| Datenzugriff (§ 147 Abs. 6 AO) | [Datenexport für die Betriebsprüfung](betriebspruefung.md) je Jahr: CSV-Tabellen mit index.xml nach dem Beschreibungsstandard |

### Verfahrensdokumentation

Die GoBD verlangen eine Beschreibung, wie die Buchhaltung organisiert ist. Billbird erzeugt sie unter
*Einstellungen → Buchhaltung → Verfahrensdokumentation*:

- Die Gliederung und alles, was Billbird über sich selbst weiß (Nummernkreise, Benutzer mit Zwei-Faktor-Anmeldung,
  aktive Schnittstellen wie Bankabruf und Stripe, Kleinunternehmer-Status), trägt das Programm ein.
- Deine Angaben – Tätigkeit, Zuständigkeiten, Server, Datensicherung, Umgang mit Papierbelegen, Barzahlungen –
  ergänzt du im Formular. Pflichtfelder sind markiert.
- Jede gespeicherte Fassung ist eine eigene, unveränderliche **Version** mit Gültigkeitsdatum und als PDF abrufbar.
  Ändert sich etwas (neuer Server, Stripe angebunden), eine neue Fassung speichern.
- Die eingesetzte **Programmversion** von Billbird steht im Abschnitt „Eingesetzte Systeme“, zusammen mit allen
  Versionen, die seit dem Einsatz liefen, und dem Datum ihres ersten Starts (Billbird vermerkt das beim Start,
  unveränderlich). Nach einem Update deshalb eine neue Fassung speichern; was sich geändert hat, steht im
  [Änderungsprotokoll](../CHANGELOG.md).

Die Angaben stehen nur in deiner Datenbank. Aufbewahrung: 10 Jahre.

### Aufbewahrungsfristen

Seit 2025 (Bürokratieentlastungsgesetz IV), jeweils ab Ende des Kalenderjahres:

| Unterlage | Frist |
|---|---|
| Rechnungen und Buchungsbelege | 8 Jahre |
| Bücher, Aufzeichnungen, EÜR, Organisationsunterlagen (inkl. Verfahrensdokumentation) | 10 Jahre |
| empfangene und abgesandte Geschäftsbriefe (z. B. Mahnungen, siehe [Mahnwesen](mahnwesen.md), und Angebote, aus denen ein Auftrag wurde) | 6 Jahre |

Siehe [Datensicherung](datensicherung.md).

## EÜR (§ 4 Abs. 3 EStG)

- **Zufluss- und Abflussprinzip** (§ 11 EStG): Es zählt das Zahlungsdatum, nicht das Rechnungsdatum. Offene
  Rechnungen, unbezahlte Belege, nicht zugeordnete Bankbuchungen und offene Erstattungen zeigt die EÜR als Hinweis.
- **Teilzahlungen** zählen jeweils an ihrem Tag. Jede Zahlung wird im Verhältnis der Rechnung in Netto und
  Umsatzsteuer aufgeteilt (kumuliert gerundet, sodass alle Zahlungen zusammen genau Netto und Steuer der Rechnung
  ergeben). Bei Storno einer teilweise bezahlten Rechnung ist genau das Gezahlte zu erstatten.
- **Forderungsausfall:** Ein uneinbringlicher Rest wird ausgebucht, ist aber nie geflossen und ändert die EÜR
  nicht; die Umsatzsteuer darauf wird nach § 17 Abs. 2 Nr. 1 UStG berichtigt (siehe [Forderungsausfall](forderungsausfall.md)).
- **10-Tage-Regel:** Regelmäßig wiederkehrende Zahlungen vom 22.12. bis 10.01. lassen sich dem Jahr zuordnen, zu
  dem sie wirtschaftlich gehören. Bei einer Rechnung gilt das für die Zahlung(en) am Tag der vollständigen Zahlung;
  die Prüfliste nennt genau diesen Betrag. Ausbuchungen (Forderungsausfall) erscheinen dort nicht – es ist nichts
  geflossen.
- **Kleinunternehmer-Status:** Jedes Jahr wird mit dem Status seiner Zeiträume gerechnet (siehe
  [Kleinunternehmer](#kleinunternehmer--19-ustg)), auch nach einem späteren Wechsel. Zahlungen auf Rechnungen und
  Belege mit Erlösen (z. B. aus Stripe oder einem App-Store) als Kleinunternehmer stehen brutto in der Zeile
  *Betriebseinnahmen als Kleinunternehmer*, die übrigen netto unter *Umsatzsteuerpflichtige Betriebseinnahmen* mit eigener Zeile für die Umsatzsteuer; in einem Jahr mit Wechsel gibt
  es beide. Passen Rechnungen des Jahres nicht zu den eingetragenen Zeiträumen (z. B. weil ein Wechsel fehlt), warnen
  die Prüfliste der EÜR und das Anlageverzeichnis.
- **Anlagegüter** zählen über die Abschreibung (linear monatsgenau oder Sammelposten) ab der Anschaffung, nicht bei
  Zahlung; Restbuchwerte bei Abgang. Das Anlageverzeichnis führt Billbird mit, siehe [Anlagegüter](anlagen.md).
- **Bewirtung:** der nicht abziehbare Anteil (30 %) wird herausgerechnet.
- Positionen nach den Zeilen der Anlage EÜR, darunter deine eigenen Kategorien.

## Datenschutz (DSGVO)

- Billbird läuft auf deinem eigenen Server. Schriften, Icons und Skripte werden vom eigenen Server geladen, nie von
  fremden Diensten; die Oberfläche setzt nur ein Anmelde-Cookie.
- Daten gehen nur an die Dienste, die du selbst einrichtest: deinen Mailserver, Enable Banking, Stripe.
- Über das [Kundenportal](kundenportal.md) sind Dokumente für jeden abrufbar, der den geheimen Link kennt. Links nur
  an den jeweiligen Kunden geben, bei Bedarf befristen oder widerrufen; die Portalseite setzt keine Cookies.
- Kundendaten unterliegen den Aufbewahrungsfristen und dürfen so lange nicht gelöscht werden; Kunden lassen sich
  archivieren.
- Für die eingebundenen Dienste ggf. Auftragsverarbeitungsverträge abschließen und sie im
  Verarbeitungsverzeichnis aufführen.
