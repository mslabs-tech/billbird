# Bankumsätze

Billbird braucht die Bankumsätze, um Zahlungseingänge den Rechnungen zuzuordnen, Ausgaben zu erfassen und die EÜR nach
dem tatsächlichen Zahlungsdatum zu rechnen. Die Umsätze kommen entweder automatisch über einen
Kontoinformationsdienst oder per Datei. Billbird liest nur und kann keine Überweisungen auslösen.

## Automatischer Kontoabruf (empfohlen)

Läuft über [Enable Banking](https://enablebanking.com) (PSD2-Kontoinformationsdienst, für eigene Konten kostenlos)
und funktioniert mit den meisten Banken in Europa. Die Freigabe gilt bis zu 180 Tage, danach unter **Bank** neu
verbinden; die Übersicht warnt 14 Tage vorher.

1. Auf enablebanking.com registrieren → **Control Panel → Applications → Add application**, Umgebung **Production**.
2. Als Redirect-URL `https://<deine-domain>/bank/connect/callback` eintragen. Den privaten Schlüssel (`.pem`) herunterladen.
3. Die Anwendung über **„Activate by linking accounts“** mit dem eigenen Konto freischalten.
4. Den Schlüssel auf den Server legen, z. B. `./secrets/enablebanking.pem` (nur für root lesbar), und in
   `docker-compose.yml` einbinden (siehe die auskommentierten Zeilen dort).
5. Umgebungsvariablen setzen: `ERP_BASE_URL=https://<deine-domain>`, `ERP_EB_APP_ID=<Application ID>`,
   `ERP_EB_KEY_FILE=/run/secrets/enablebanking.pem`.
6. Container neu starten → **Bank → Bankkonto verbinden** → nach der Bank suchen → bei der Bank anmelden und
   freigeben. Manche Banken laufen unter dem Namen ihrer Mutterbank; findet die Suche deine Bank nicht, nach dieser
   suchen.

Abgerufen wird beim Verbinden, dann alle 8 Stunden (`ERP_BANK_SYNC_HOURS`) und per Knopf „Jetzt abrufen“. Banken
erlauben ohne dein Zutun nur etwa 4 Abrufe pro Tag. Nach jedem Abruf laufen Abgleich und Regeln.

## Import per Datei

Im Online-Banking die Umsätze als **CSV** oder **CAMT.053** (XML) exportieren und unter **Bank** hochladen.

Der CSV-Import erkennt die Spalten am Namen (Buchungstag, Betrag bzw. Soll/Haben, Auftraggeber/Empfänger,
Verwendungszweck, IBAN), die Zeichenkodierung (UTF-8 oder Latin-1) und das Trennzeichen. Getestet u. a. mit einem
echten FYRST-Export, bei dem runde Beträge ohne „,00“ stehen. Klappt der Import einer Bank nicht, bitte ein
Beispiel mit erfundenen Werten als Fehlerbericht einreichen.

Ist ein Betrag nicht lesbar oder steht in einer CAMT-Datei ein ungültiges Datum (z. B. 29.02. in einem Jahr ohne
Schalttag), bricht der Import mit einer Meldung ab und übernimmt keine Buchung der Datei – lieber gar nichts als
eine fehlende oder falsch datierte Buchung. In CSV-Dateien gelten Zeilen ohne lesbares Datum als Leer-, Summen- oder
Saldozeilen und werden übersprungen.

## Keine Doppelungen

- Jede Buchung erhält je Quelle einen festen Schlüssel: beim CSV-Import aus Datum, Betrag, IBAN, Name und Zweck,
  beim Abruf die Referenz der Bank. Bekannte Schlüssel werden übersprungen. Erneute oder überlappende Exporte sind
  also gefahrlos.
- Kommt eine Buchung aus einer **anderen Quelle** (CSV ↔ Abruf ↔ CAMT), wird sie einer vorhandenen Buchung
  zugeordnet statt neu angelegt. Voraussetzung: gleicher Betrag und gleicher Tag, oder bis 3 Tage Abstand bei
  gleicher IBAN bzw. gleichem Namen, und der vorhandenen Buchung ist aus dieser Quelle noch nichts zugeordnet. Der
  Schlüssel wird dort vermerkt, sodass auch spätere Importe beider Quellen nichts doppelt anlegen.
- Mehrere echte, gleiche Zahlungen (z. B. zweimal 5 € Parken am selben Tag) bleiben einzeln erhalten.

## Automatischer Abgleich

Nach jedem Import bzw. Abruf werden neue Buchungen chronologisch (älteste zuerst) in dieser Reihenfolge geprüft;
die erste passende Stufe gewinnt.

**Zahlungseingänge**

1. Rechnungsnummer einer offenen Rechnung steht im Verwendungszweck **und** der Betrag ist nicht höher als der
   noch offene Betrag → Zahlung am Buchungstag. Deckt sie den offenen Betrag, ist die Rechnung bezahlt, sonst ist
   es eine **Teilzahlung** und die Rechnung bleibt mit dem Rest offen. Ein höherer Betrag wird nicht automatisch
   zugeordnet. Nennt die Rechnung [Skonto](skonto.md) und kam die Zahlung bis zum letzten Skontotag, wird ein Rest
   bis zur Höhe des Skontos als Skonto abgezogen und die Rechnung ist bezahlt.
2. Eine **Regel** (unter *Bank → Regeln*) passt → neue Rechnung über den Betrag, bezahlt am Buchungstag
   (für Zahlungen ohne vorherige Rechnung, z. B. Daueraufträge von Kunden). Details unter
   [Regeln für Zahlungseingänge](#regeln-für-zahlungseingänge).
3. **Gelernt** (sonstige Einnahmen, z. B. Werbeerlöse über einen Zahlungsdienst): wie bei Abbuchungen (Stufe 3
   unten), gelernt aus früheren Eingängen desselben Auftraggebers, die als *sonstige Einnahme* erfasst wurden.
   Automatisch verbucht wird nur ein eindeutiger Vorschlag und nur, wenn keine offene Rechnung genau diesen Betrag
   erwartet – sonst könnte es die Zahlung einer Rechnung sein; der Vorschlag steht dann zum Übernehmen in der
   Bankliste. Eingänge lernen nur aus Eingängen, Abbuchungen nur aus Abbuchungen.

**Abbuchungen**

1. Ein unbezahlter Beleg mit gleichem Betrag und passendem Lieferanten (oder seiner Belegnummer im Zweck) →
   Beleg bezahlt.
2. Eine **Ausgaberegel** passt → neuer Beleg mit Kategorie und Steuersatz der Regel.
3. **Gelernt:** Billbird schlägt aus früheren Buchungen desselben Empfängers (gleiche IBAN oder gleicher Name) eine
   Kategorie vor; gleicher Betrag und ähnlicher Zweck zählen stärker, neuere Beispiele mehr. Automatisch verbucht
   (und als „gelernt“ markiert) wird nur ein **eindeutiger** Vorschlag: mindestens 85 % der Beispiele stimmen
   überein, bei mindestens drei Beispielen bzw. zwei mit genau diesem Betrag. Sonst erscheint der Vorschlag zum
   Übernehmen in der Bankliste („übernehmen“ legt den Beleg mit Kategorie, Lieferant und Steuersatz des Vorbilds
   an, bezahlt am Buchungstag). Jede Zuordnung von Hand ist ein neues Beispiel; Ignorieren wird nur vorgeschlagen,
   nie automatisch ausgeführt. Das automatische Verbuchen lässt sich in den Einstellungen abschalten.

Was nicht passt, bleibt unter *Bank* als „neu“ zum Zuordnen, Anlegen eines Belegs oder Ignorieren (z. B.
Privatentnahmen). Jede Zuordnung lässt sich zurücksetzen.

**Von Hand zuordnen:** Ein Zahlungseingang wird bis zur Höhe des offenen Betrags als Zahlung zur Rechnung erfasst
(weniger = Teilzahlung). Ist die Buchung höher, wird nur der offene Betrag verbucht und ein Hinweis angezeigt; den
Mehrbetrag (z. B. Mahngebühr, Doppelzahlung) bitte gesondert erfassen. Wird eine Zuordnung zurückgesetzt, entfällt
genau die Zahlung aus dieser Buchung; die Rechnung ist dann wieder (teilweise) offen. Zahlungen einer stornierten
Rechnung lassen sich nicht mehr ändern, weil die Stornorechnung genau das Gezahlte erstattet.

Ist [Stripe](stripe.md) eingerichtet, werden Buchungen mit „Stripe“ im Namen oder Zweck nie als Rechnungszahlung
oder Beleg gedeutet, sondern der Stripe-Auszahlung zugeordnet (Geldtransit, keine Einnahme). Klappt das nicht
automatisch, bietet die Liste bei passendem Betrag *als Stripe-Auszahlung zuordnen* an
(siehe [Stripe: Auszahlungen](stripe.md#auszahlungen-und-bankabgleich)).

## Regeln für Zahlungseingänge

Eine Regel macht aus einem passenden Zahlungseingang eine Rechnung, die schon bezahlt ist. Das passt für Kunden, die
per Dauerauftrag oder vorab zahlen, ohne vorher eine Rechnung zu bekommen. Anlegen unter *Bank → Regeln* oder in der
Bankliste bei einer Buchung über „Regel“ (Name, IBAN und Betrag werden dann übernommen).

| Feld | Bedeutung |
|---|---|
| Auftraggeber enthält / IBAN ist / Verwendungszweck enthält | Bedingungen; mindestens eine angeben, alle angegebenen müssen passen (Groß/klein egal) |
| Betrag ab / bis | optionale Grenzen. Bei einem festen Monatsbeitrag beide auf den Beitrag setzen: Ein abweichender Betrag (z. B. zwei Monate auf einmal) bleibt dann zum Prüfen in der Bankliste |
| Kunde, Kategorie, Einheit, USt. | für die erzeugte Rechnung; der eingegangene Betrag ist der Bruttobetrag |
| Positionstext | mit Platzhaltern `{zweck}`, `{auftraggeber}`, `{monat}` (Monat der Buchung, z. B. „Dezember 2026“) und `{datum}` (Buchungstag) |
| Leistungszeitraum | **Buchungstag** (Vorgabe) oder **Kalendermonat der Buchung**: Ein Eingang am 03.02.2028 ergibt den Leistungszeitraum 01.02.–29.02.2028. Er steht im PDF und in der E-Rechnung |
| Rechnung sofort festschreiben | sonst bleibt ein Entwurf zum Prüfen. Rechnungsdatum ist in beiden Fällen der Tag, an dem die Regel greift (Import bzw. Abruf), nicht der Buchungstag – im Entwurf vor dem Festschreiben änderbar. „Bezahlt am“ ist der Buchungstag |
| automatisch per E-Mail senden | nur zusammen mit „sofort festschreiben“; die Rechnung geht mit PDF und E-Rechnung an die E-Mail-Adresse des Kunden (Texte aus den [E-Mail-Einstellungen](email.md)) |
| Zahlung erwartet, Toleranz | optional: monatlich, alle 2 Monate, vierteljährlich, halbjährlich oder jährlich, Toleranz 0–60 Tage (Vorgabe 7). Siehe *Ausbleibende Zahlung* |

Die erste passende Regel gewinnt. Passt die Rechnungsnummer einer offenen Rechnung (Stufe 1), greift keine Regel.
Eine Regel und eine wiederkehrende Rechnung (*Wiederkehrend*) für denselben Kunden und dieselbe Leistung ergeben
doppelte Rechnungen – für einen Dauerauftrag also nur die Regel verwenden.

**Versand:** Verschickt wird direkt nach dem Import bzw. Abruf, und zwar jede Rechnung genau einmal (sie entsteht
nur einmal aus der Buchung; ein erneuter Import legt nichts neu an). Hat der Kunde keine E-Mail-Adresse, ist der
Mailversand nicht eingerichtet oder schlägt er fehl, bleibt die Rechnung festgeschrieben und bezahlt, aber
unversendet. Ein Hinweis „nicht versendet … bitte von Hand senden“ steht in der Meldung nach dem Import und – auch
beim automatischen Kontoabruf im Hintergrund – in den [Hinweisen der Übersicht](hinweise.md#nicht-automatisch-versendet),
bis die Rechnung versendet ist. Ein fehlgeschlagener Versuch steht zusätzlich im Versandprotokoll der Rechnung.

**Ausbleibende Zahlung:** Ist ein Rhythmus eingestellt, rechnet Billbird ab der letzten Zahlung weiter
(letzte Zahlung + Rhythmus = erwartet; am Monatsende z. B. 31.01. + 1 Monat = 28. bzw. 29.02.). Ist danach auch die
Toleranz verstrichen, ohne dass etwas kam, erscheint in den [Hinweisen](hinweise.md) „Erwartete Zahlung von … ist
ausgeblieben“ – etwa wenn ein Kunde seinen Dauerauftrag gekündigt hat. Als Zahlung zählt jeder Eingang der letzten
450 Tage, der die Bedingungen der Regel (Auftraggeber, IBAN, Verwendungszweck) erfüllt, **ohne** die Betragsgrenzen
und egal ob von der Regel oder von Hand verbucht. Vor der ersten Zahlung gibt es keine Erwartung. Der Hinweis
verschwindet mit der nächsten Zahlung oder wenn die Regel inaktiv bzw. der Rhythmus abgeschaltet ist.

Beim Speichern einer Regel werden auch ältere, noch offene Buchungen geprüft. Bei eingeschaltetem Versand gehen
deren Rechnungen dann ebenfalls hinaus – sollen alte Monate keine Mail auslösen, die Regel zuerst ohne Versand
speichern und den Versand danach einschalten.

Rechnungsrecht (Hilfe, keine Steuerberatung): Eine Rechnung darf nach der Zahlung ausgestellt werden. An
Unternehmer ist sie innerhalb von sechs Monaten nach der Leistung Pflicht (§ 14 Abs. 2 UStG), an Privatpersonen
im Regelfall nicht. Als Leistungszeitpunkt genügt der Kalendermonat (§ 31 Abs. 4 UStDV).

## Liste, Suche und Export

Die Liste unter *Bank* hat Reiter für den Stand (**Offen**, **Zugeordnet**, **Ignoriert**, **Alle**) und für die
Richtung (**Eingänge**, **Abbuchungen**). Darunter lässt sie sich eingrenzen:

| Feld | Wirkung |
|---|---|
| Suche | Auftraggeber/Empfänger, IBAN (Leerzeichen egal), Verwendungszweck, Notiz; ein Betrag mit Komma (z. B. `19,99`) findet Eingänge und Abbuchungen über genau diesen Betrag |
| Jahr | Buchungsjahr |
| von / bis | Buchungstag, jeweils einschließlich |

Ein ungültiges Datum wird nicht berücksichtigt und oben gemeldet. Unter der Liste stehen Anzahl, Summe der Eingänge,
Summe der Abbuchungen und Saldo **aller** Treffer. Gezeigt werden höchstens die neuesten 1.000 Buchungen; dann
erscheint ein Hinweis, den Filter einzugrenzen.

Nach einer Aktion in der Liste (zuordnen, ignorieren, Vorschlag übernehmen, lösen) bleibt der Filter erhalten. Die
Seite lädt dabei nicht neu: Nur die Liste wird aktualisiert, die Scrollposition bleibt, und die Meldung (z. B.
„Beleg … angelegt“) erscheint an der Stelle der bearbeiteten Buchung. Ohne JavaScript wird die Seite wie gewohnt neu
geladen.

**CSV-Export** (Knopf neben dem Filter): alle Treffer zum aktuellen Filter ohne Begrenzung, Semikolon-getrennt,
UTF-8 – Spalten Buchungstag, Wertstellung, Auftraggeber/Empfänger, IBAN, Verwendungszweck, Betrag (Abbuchungen
negativ), Währung, Status, Rechnung, Beleg, Notiz. Texte, die mit `=`, `+`, `-` oder `@` beginnen, bekommen ein
vorangestelltes `'`, damit eine Tabellenkalkulation sie nicht als Formel ausführt.

## Datenschutz

Die Umsätze liegen nur in deiner Datenbank; Enable Banking reicht sie von der Bank durch. Der private Schlüssel
der Anwendung liegt nur als Datei auf dem Server und nicht im Backup.
