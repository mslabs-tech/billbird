# Stripe

Billbird funktioniert mit jedem Stripe-Konto. Es übernimmt Zahlungen, Gebühren, Erstattungen und Auszahlungen
in die Buchhaltung. Stripe ist dabei nur der Zahlungsanbieter: Die Rechnungen schreibt Billbird und verschickt
sie auf Wunsch selbst.

> Steuerliche Hinweise auf dieser Seite sind eine Hilfe, keine Steuerberatung.

- [Zwei Arten, Stripe zu nutzen](#zwei-arten-stripe-zu-nutzen)
- [Einrichten](#einrichten)
- [Webhook (sofortige Rechnungen)](#webhook-sofortige-rechnungen)
- [Was mit welcher Bewegung passiert](#was-mit-welcher-bewegung-passiert)
- [Woher die Rechnungsangaben kommen](#woher-die-rechnungsangaben-kommen)
- [Prüfliste](#prüfliste)
- [Einstellungen](#einstellungen)
- [Ausprobieren im Testmodus](#ausprobieren-im-testmodus)
- [Fehlersuche](#fehlersuche)
- [Steuerliche Hinweise](#steuerliche-hinweise)
- [Sicherheit](#sicherheit)

## Zwei Arten, Stripe zu nutzen

| | A: Billbird legt die Rechnung an (empfohlen) | B: dein Produkt legt die Rechnung über die API an |
|---|---|---|
| Wer erzeugt die Rechnung? | Billbird, aus den Daten der Zahlung bei Stripe | dein Produkt ruft `POST /api/v1/invoices` auf ([API](api.md)) |
| Was muss dein Produkt tun? | nur über Stripe kassieren und Name, E-Mail und ggf. Anschrift abfragen | zusätzlich die Rechnung an Billbird schicken, mit `external_ref` = ID des PaymentIntents |
| Was macht die Stripe-Anbindung? | Rechnung anlegen, festschreiben, versenden | vorhandene Rechnung finden und als bezahlt markieren |

Beide Arten lassen sich mischen. Gibt es zu einer Zahlung schon eine Rechnung mit passender `external_ref`
(ID des PaymentIntents oder der Charge), legt Billbird **keine** zweite an.

Die **Rechnungsfunktion von Stripe** (Stripe Invoicing) sollte ausgeschaltet bleiben. Zahlungen zu Rechnungen,
die Stripe selbst ausgestellt hat, erfasst Billbird nur als Einnahme-Beleg, damit es keine zwei Rechnungen über
denselben Vorgang gibt. Die Zahlungsbestätigungen von Stripe („Quittungen“) sind keine Rechnungen und dürfen an bleiben.

## Einrichten

1. **Schlüssel anlegen.** In Stripe unter *Entwickler → API-Schlüssel → Eingeschränkten Schlüssel erstellen*
   einen Schlüssel nur mit **Leserechten** anlegen, mindestens für:
   - Balance (Guthabenbewegungen)
   - Balance Transaction Sources (Ursprung der Bewegungen: welche Zahlung, Erstattung oder Auszahlung)
   - Charges (Zahlungen)
   - Refunds (Erstattungen)
   - Payouts (Auszahlungen)

   Alle anderen Rechte auf „Keine“. Meldet Stripe beim Abruf ein fehlendes Recht, steht die Meldung auf der Seite
   *Stripe*; ergänze dann genau dieses Recht.
2. **Schlüssel ablegen.** Den Schlüssel (`rk_live_…`) in eine Datei auf dem Server schreiben, z. B.
   `./secrets/stripe.key` (nur für root lesbar), und in `docker-compose.yml` einbinden:
   ```yaml
   environment:
     ERP_STRIPE_KEY_FILE: /run/secrets/stripe.key
   volumes:
     - ./secrets/stripe.key:/run/secrets/stripe.key:ro
   ```
   Einfacher, aber weniger geschützt: `ERP_STRIPE_KEY=rk_live_…` in die `.env` neben `docker-compose.yml`
   schreiben (`chmod 600 .env`). Die mitgelieferte `docker-compose.yml` reicht den Wert in den Container durch.
   Der Schlüssel liegt nie in der Datenbank und ist deshalb auch nicht im Backup.
3. **Neu starten** (`docker compose up -d`, das erstellt den Container mit den neuen Werten neu; ein bloßes
   `docker compose restart` übernimmt geänderte Umgebungsvariablen nicht). Im Log steht `stripe-anbindung aktiv`.
4. **Einstellungen** unter *Stripe* ausfüllen (siehe [Einstellungen](#einstellungen)), vor allem *Übernehmen ab*.
5. **Jetzt abrufen** klicken und die Liste *Zu prüfen* durchsehen.

Danach ruft Billbird alle 6 Stunden ab (`ERP_STRIPE_SYNC_HOURS`). Für Rechnungen sofort nach der Zahlung
zusätzlich den Webhook einrichten.

Ein voller Geheimschlüssel (`sk_…`) funktioniert auch, wird aber nicht empfohlen: Billbird liest nur und braucht keine
Schreibrechte. Öffentliche Schlüssel (`pk_…`) werden abgelehnt.

## Webhook (sofortige Rechnungen)

Mit dem Webhook benachrichtigt Stripe Billbird bei jeder Zahlung. Die Rechnung entsteht dann wenige Sekunden
später und geht, wenn eingeschaltet, sofort per E-Mail an den Kunden.

### Einrichten

1. In Stripe unter *Entwickler → Webhooks → Endpunkt hinzufügen*:
   - **URL:** `https://<deine-adresse>/stripe/webhook`
   - **Ereignisse:**

     | Ereignis | wofür |
     |---|---|
     | `charge.succeeded` | Zahlung eingegangen → Rechnung |
     | `charge.refunded` | Erstattung → Storno |
     | `payout.paid` | Auszahlung unterwegs → Zuordnung zur Bankbuchung vorbereiten |

     Weitere Ereignisse schaden nicht. Jedes gültige Ereignis stößt nur einen Abruf an; was zu tun ist, ermittelt
     Billbird aus dem Abruf, nicht aus dem Ereignis. Ohne `charge.refunded` und `payout.paid` kommen diese
     Vorgänge spätestens mit dem nächsten regelmäßigen Abruf.
2. Das **Signaturgeheimnis** des Endpunkts (`whsec_…`, in Stripe beim Endpunkt unter „Signaturgeheimnis“) in eine
   Datei schreiben und einbinden:
   ```yaml
   environment:
     ERP_STRIPE_WEBHOOK_SECRET_FILE: /run/secrets/stripe-webhook.key
   volumes:
     - ./secrets/stripe-webhook.key:/run/secrets/stripe-webhook.key:ro
   ```
3. Der Pfad `/stripe/webhook` muss **von außen** erreichbar sein. Ist Billbird sonst nur aus dem VPN oder per
   IP-Freigabe erreichbar, gib im Reverse Proxy nur diesen einen Pfad frei (Beispiele in
   [Installation](einrichtung.md#zugriff-einschränken-empfohlen)).
4. Neu starten. Im Log steht `stripe-benachrichtigungen aktiv`. In Stripe beim Endpunkt *Testereignis senden*
   wählen; auf der Seite *Stripe* in Billbird steht danach „Letzte Benachrichtigung: …“.

### Was beim Eingang passiert

1. Billbird prüft die Signatur (HMAC-SHA256 mit dem Signaturgeheimnis) und das Alter (höchstens 5 Minuten).
   Ungültig → Antwort `400`, nichts passiert.
2. Gehört das Ereignis zum anderen Modus (Testereignis bei Live-Schlüssel oder umgekehrt) → Antwort `200`,
   nichts passiert.
3. Sonst Antwort `200` an Stripe und nach etwa 5 Sekunden ein Abruf. Mehrere Ereignisse kurz hintereinander
   ergeben einen Abruf. Findet der Abruf noch nichts Neues (Stripe bucht manche Zahlungsarten leicht verzögert),
   wird nach einer Minute ein zweites Mal abgerufen.

Den **Inhalt** des Ereignisses verwendet Billbird nicht. Wiederholt Stripe ein Ereignis, oder schickt jemand ein
abgefangenes Ereignis erneut, entsteht nichts doppelt: Jede Bewegung wird genau einmal verarbeitet.

| Antwort | Bedeutung |
|---|---|
| `200` | angenommen |
| `400` | Signatur fehlt, falsch oder zu alt |
| `404` | Stripe oder Webhook ist in Billbird nicht eingerichtet |
| `413` | Nachricht größer als 1 MiB |

## Was mit welcher Bewegung passiert

Billbird liest die **Guthabenbewegungen** (Balance Transactions) deines Stripe-Kontos. Jede Bewegung wird genau
einmal verarbeitet und mit ihrem Ergebnis gespeichert. Ein erneuter Abruf ändert nichts mehr.

| Bewegung bei Stripe | Ergebnis in Billbird |
|---|---|
| **Zahlung**, Rechnung existiert schon (`external_ref` = PaymentIntent- oder Charge-ID) | Rechnung wird zum Tag der Zahlung als bezahlt markiert. Ist sie noch Entwurf oder weicht der Betrag ab → Prüfliste. |
| **Zahlung** zu einer Rechnung, die **Stripe** ausgestellt hat | Einnahme-Beleg (keine zweite Rechnung). Bei Regelbesteuerung zusätzlich auf die Prüfliste: Steuersatz mit der Stripe-Rechnung abgleichen. |
| **Zahlung**, sonst | neue Rechnung, bezahlt am Tag der Zahlung, festgeschrieben und – wenn eingestellt – per E-Mail verschickt |
| **Volle Erstattung** | Stornorechnung; die Erstattung zählt am Tag der Erstattung als Ausgabe ([§ 11 EStG](rechtliches.md#storno-und-erstattung)) |
| **Erstattung** zu einer Stripe-Rechnung | negativer Einnahme-Beleg am Tag der Erstattung |
| **Teilerstattung** | Prüfliste (Rechnung stornieren und neu stellen oder Gutschrift von Hand) |
| **Gebühr** (je Zahlung oder eigene Gebühr wie Radar) | ein Ausgabe-Beleg **je Monat** mit der Summe aller Gebühren des Monats, Datum = letzter Gebührentag |
| **Auszahlung** aufs Bankkonto | offen, bis die Bankbuchung da ist, dann zugeordnet – Geldtransit, **keine** Einnahme |
| **Einzug vom Bankkonto** (negatives Stripe-Guthaben, z. B. nach einer Erstattung) | offen, bis die Abbuchung da ist, dann zugeordnet – Geldtransit, **keine** Ausgabe |
| **Fremdwährung** (nicht EUR) | Prüfliste |
| **Rückbuchung, Anpassung, sonstige Arten** | Prüfliste |

### Auszahlungen und Bankabgleich

Stripe überweist das Guthaben gesammelt auf dein Bankkonto. Diese Bankbuchung ist **keine** Einnahme, die
Einnahmen sind schon mit den einzelnen Zahlungen erfasst. Billbird ordnet sie deshalb der Auszahlung zu, wenn:

- der Betrag genau übereinstimmt,
- „Stripe“ im Namen oder Verwendungszweck der Bankbuchung steht und
- die Buchung zwischen 5 Tagen vor und 10 Tagen nach der Auszahlung bei Stripe liegt.

Dasselbe gilt in die Gegenrichtung: Ist dein Stripe-Guthaben negativ (etwa weil eine Erstattung höher war als die
Einnahmen seit der letzten Auszahlung) und zieht Stripe den Betrag vom Bankkonto ein, wird diese Abbuchung dem Einzug
zugeordnet. Sie ist ebenfalls Geldtransit, **keine** Ausgabe – Erstattung und Gebühren sind schon einzeln erfasst.
Meist verrechnet Stripe ein negatives Guthaben aber einfach mit der nächsten Auszahlung.

Solange Stripe eingerichtet ist, werden Bankbuchungen mit „Stripe“ im Text nie als Zahlung einer Rechnung oder als
Beleg gedeutet. Setzt du eine zugeordnete Bankbuchung unter *Bank* zurück (*lösen*), ist die Auszahlung wieder offen.

**Von Hand zuordnen:** Greift die automatische Zuordnung nicht (z. B. mehr als 10 Tage Abstand oder „Stripe“ fehlt
im Buchungstext), zeigt die Liste unter *Bank* bei jeder offenen Buchung, deren Betrag genau zu einer offenen
Auszahlung bzw. einem Einzug passt, die Auswahl *als Stripe-Auszahlung zuordnen*. Angeboten werden nur Auszahlungen
mit genau diesem Betrag; Billbird prüft beim Speichern noch einmal, dass Auszahlung und Buchung offen sind und der
Betrag stimmt. Die Zuordnung steht im Änderungsprotokoll und lässt sich mit *lösen* zurücknehmen.

### Gebühren

Der Gebührenbeleg eines Monats heißt intern `stripe-gebuehren-JJJJ-MM` und wird bei jedem Abruf aus der Summe aller
Gebühren des Monats **neu berechnet**. Spät eintreffende Gebühren ändern also den Betrag, es entsteht kein zweiter
Beleg. Bringt ein Abruf Gebühren aus mehreren Monaten, bekommen die neuen Belege ihre Nummern in zeitlicher Reihenfolge. Kategorie ist „Kontoführung, Zahlungsgebühren“ oder die unter *Einstellungen* gewählte. Erfasst wird ohne
Vorsteuer, siehe [Steuerliche Hinweise](#steuerliche-hinweise).

### Abrufzeitraum

Beim ersten Abruf ab *Übernehmen ab* (leer: die letzten 90 Tage), danach ab 3 Tage vor dem letzten erfolgreichen
Abruf. Die Überlappung ist gewollt; schon Verarbeitetes wird erkannt.

Billbird merkt sich den frühesten Tag, ab dem schon abgerufen wurde. Setzt du *Übernehmen ab* später auf einen
**früheren** Tag, holt der nächste Abruf die Bewegungen ab diesem Tag nach (die Seite weist beim Speichern darauf
hin). Schon Verarbeitetes wird erkannt, nichts entsteht doppelt. Rechnungen zu nachgeholten Zahlungen werden
**nicht** automatisch per E-Mail verschickt, auch wenn *Sofort per E-Mail schicken* eingeschaltet ist – sonst
bekämen Kunden unerwartet Monate alte Rechnungen; bei Bedarf von Hand senden. Nachgeholte Rechnungen bekommen die
nächsten freien Nummern, ihre Nummern folgen also nicht dem Zahlungsdatum. Danach ruft Billbird wieder nur den
kurzen Zeitraum ab. Nach dem Update von einer älteren Version, die sich den Zeitraum noch nicht gemerkt hat, holt der
erste Abruf einmal alles ab *Übernehmen ab*.

## Woher die Rechnungsangaben kommen

| Rechnungsangabe | Quelle bei Stripe |
|---|---|
| Kunde | Kunden-ID der Zahlung (`cus_…`), sonst E-Mail, sonst neuer Kunde in Billbird |
| Name | `billing_details.name` (Pflicht – fehlt er, Prüfliste) |
| E-Mail | `billing_details.email`, sonst `receipt_email` |
| Anschrift, Land | `billing_details.address` |
| Leistung | Metadatum `invoice_description` der Charge, sonst Beschreibung der Zahlung, sonst Standardtext aus den Einstellungen (fehlt alles: Prüfliste) |
| Betrag | gezahlter Betrag, bei Regelbesteuerung als **Bruttopreis** mit dem Standardsteuersatz |
| Rechnungs- und Zahlungsdatum | Tag der Zahlung bei Stripe (deutsche Zeit) |
| Nummer | nächste Nummer aus dem Nummernkreis von Billbird |

Für deinen Bezahlvorgang heißt das:

- **Name und E-Mail** abfragen.
- Bei Beträgen über **250 € brutto** die vollständige **Rechnungsanschrift** abfragen (Pflichtangabe nach § 14 UStG).
  Bei Stripe Checkout: `billing_address_collection: "required"`. Fehlt sie, bleibt die Rechnung ein Entwurf auf der
  Prüfliste.
- Die **Leistung** beschreiben, z. B. über die Beschreibung des PaymentIntents (bei Checkout
  `payment_intent_data.description`), oder einen Standardtext in den Einstellungen hinterlegen. Metadaten des
  PaymentIntents liest Billbird nicht, nur die der Charge.

Kunden mit Land außerhalb Deutschlands bekommen einen **Entwurf** und landen auf der Prüfliste, weil dann andere
Steuerregeln gelten können (z. B. Reverse Charge, OSS).

## Prüfliste

Unter *Stripe → Zu prüfen* steht alles, was Billbird nicht sicher selbst verbuchen kann, mit Grund und Link zur
Rechnung bzw. zum Beleg. Erledige den Vorgang von Hand und hake ihn dann mit **erledigt** ab (optional mit Notiz,
die gespeichert wird).

| Hinweis | was tun |
|---|---|
| keine Kundennamen / keine Leistungsbeschreibung | Rechnung von Hand anlegen, bezahlt am angegebenen Tag; künftig im Bezahlvorgang abfragen bzw. Standardtext setzen |
| Kunde im Ausland | Entwurf prüfen (Steuersatz, ggf. USt-IdNr. und Hinweis), dann festschreiben |
| Entwurf angelegt, Festschreiben nicht möglich | Grund steht dabei, meist fehlende Anschrift über 250 €; ergänzen und festschreiben |
| Betrag weicht ab | vorhandene Rechnung und Zahlung vergleichen |
| Teilerstattung | Rechnung stornieren und neu stellen oder Gutschrift erfassen |
| Rechnung von Stripe ausgestellt – Umsatzsteuer angenommen | Steuersatz im Beleg mit der Stripe-Rechnung abgleichen |
| nicht versendet | Rechnung öffnen und von Hand per E-Mail senden |
| Währung … | Vorgang von Hand in Euro erfassen |

## Einstellungen

Unter *Stripe → Einstellungen*:

| Einstellung | Wirkung |
|---|---|
| Übernehmen ab | frühester Tag für den Abruf; leer = die letzten 90 Tage. Auf den Tag setzen, ab dem Billbird die Buchhaltung führt. |
| Leistungsbeschreibung | Text, wenn die Zahlung keine Beschreibung hat |
| Erlöskategorie | Kategorie der neuen Rechnungen |
| Kategorie für Gebühren | Kategorie des monatlichen Gebührenbelegs |
| Nur als Entwurf anlegen | Rechnungen werden nicht festgeschrieben; du prüfst und schreibst selbst fest |
| Sofort per E-Mail schicken | neue Rechnungen gehen mit PDF und E-Rechnung an den Kunden. Betreff und Text aus *Einstellungen → E-Mail*. Setzt eingerichteten [E-Mail-Versand](email.md) voraus. Gilt nicht für nachgeholte Zahlungen (siehe [Abrufzeitraum](#abrufzeitraum)). |

## Ausprobieren im Testmodus

1. In Stripe in den **Testmodus** wechseln und dort einen eingeschränkten Schlüssel (`rk_test_…`) anlegen.
2. Billbird lokal starten: `ERP_STRIPE_KEY=rk_test_… make run`.
3. Mit der [Stripe CLI](https://docs.stripe.com/stripe-cli) Ereignisse an den lokalen Server weiterleiten:
   ```bash
   stripe listen --forward-to localhost:8080/stripe/webhook
   # gibt das Signaturgeheimnis aus: whsec_…
   ERP_STRIPE_KEY=rk_test_… ERP_STRIPE_WEBHOOK_SECRET=whsec_… make run
   stripe trigger charge.succeeded
   ```
4. Unter *Stripe* erscheint die Zahlung als Rechnung oder auf der Prüfliste (die Testzahlung der CLI hat z. B. keinen Namen).

Testmodus und Live-Modus sind bei Stripe getrennt. Für den Betrieb einen Live-Schlüssel verwenden; die Seite zeigt
an, welcher Modus aktiv ist.

## Fehlersuche

| Beobachtung | Ursache und Lösung |
|---|---|
| Menüpunkt *Stripe* zeigt nur die Anleitung, kein *Jetzt abrufen* | `ERP_STRIPE_KEY` bzw. `ERP_STRIPE_KEY_FILE` kommt nicht im Container an: Container nicht neu erstellt (`docker compose up -d`), oder eine eigene `docker-compose.yml` reicht die Variable aus der `.env` nicht durch (Zeile `ERP_STRIPE_KEY: ${ERP_STRIPE_KEY:-}` unter `environment`). Prüfen: `docker compose exec billbird env \| grep -c ERP_STRIPE_KEY` muss `1` ergeben |
| Start bricht ab mit „Stripe: …“ | Schlüssel hat ein falsches Format (`pk_…`?) oder die Datei ist nicht lesbar |
| „Fehler: Stripe 401“ | Schlüssel ungültig oder widerrufen |
| „Fehler: Stripe 403“ / fehlende Berechtigung | dem eingeschränkten Schlüssel das genannte Leserecht geben (z. B. `balance_transaction_source_read` = „Balance Transaction Sources“); der Schlüssel bleibt gleich, kein Neustart nötig |
| Stripe meldet beim Webhook `400` | falsches Signaturgeheimnis (jeder Endpunkt hat ein eigenes) oder Serverzeit falsch (Abweichung > 5 Minuten) |
| Stripe meldet beim Webhook `404` | `ERP_STRIPE_WEBHOOK_SECRET_FILE` nicht gesetzt |
| Stripe erreicht den Webhook nicht | Reverse Proxy gibt `/stripe/webhook` nicht frei oder Firewall |
| Rechnung fehlt trotz Zahlung | Prüfliste ansehen; Zahlung vor *Übernehmen ab*? → früher setzen, der nächste Abruf holt nach; *Jetzt abrufen* klicken |
| Auszahlung oder Einzug bleibt offen | Bankbuchung noch nicht da, „Stripe“ fehlt im Buchungstext oder mehr als 10 Tage Abstand → unter *Bank* bei der Buchung *als Stripe-Auszahlung zuordnen*. Wird keine Auszahlung angeboten, weicht der Betrag ab oder die Auszahlung wurde noch nicht abgerufen (vor *Übernehmen ab*? dann früher setzen und *Jetzt abrufen*) |
| Rechnung zu einer nachgeholten Zahlung nicht verschickt | gewollt: nachgeholte Zahlungen gehen nie automatisch per E-Mail raus → Rechnung öffnen und von Hand senden |
| Rechnung nicht verschickt | E-Mail-Versand nicht eingerichtet oder keine E-Mail des Kunden → Hinweis auf der Prüfliste |

Alle Abrufe, angelegten Rechnungen, Belege und Versände stehen im Änderungsprotokoll.

## Steuerliche Hinweise

*Hilfe, keine Steuerberatung – bitte mit dem Steuerberater abstimmen.*

- **Zahlungsdatum:** Billbird nimmt den Tag der Zahlung bei Stripe als Zufluss (Gutschrift im Stripe-Guthaben), nicht
  den Tag der späteren Auszahlung aufs Bankkonto.
- **Gebühren:** Stripe (Irland) stellt die Gebühren in der Regel ohne deutsche Umsatzsteuer in Rechnung. Weist die
  monatliche Gebührenrechnung „Reverse Charge“ aus, schuldest du die Umsatzsteuer darauf nach § 13b UStG –
  **auch als Kleinunternehmer**. Billbird erfasst die Gebühren ohne Vorsteuer und berechnet diese Steuer nicht.
- **Kunden im Ausland:** Bei Unternehmen in der EU kann Reverse Charge gelten, bei Verbrauchern in der EU
  ggf. der Steuersatz des Kundenlandes (OSS). Deshalb landen solche Zahlungen als Entwurf auf der Prüfliste.
- **Bruttopreis:** Bei Regelbesteuerung ist der gezahlte Betrag der Bruttopreis; die Steuer wird mit dem
  Standardsteuersatz herausgerechnet. Gilt für deine Leistung ein anderer Satz, „Nur als Entwurf anlegen“ wählen.

## Sicherheit

- Billbird **liest** bei Stripe nur, ein eingeschränkter Schlüssel ohne Schreibrechte reicht.
- Billbird legt die Version der Stripe-Schnittstelle selbst fest (`2025-02-24.acacia`). Welche Version im Stripe-Konto
  eingestellt ist, spielt keine Rolle.
- Schlüssel und Signaturgeheimnis kommen nur aus Umgebungsvariablen bzw. Dateien, nie aus der Datenbank, und
  erscheinen nicht in Fehlermeldungen oder Logs.
- Der Webhook ist der einzige Pfad ohne Anmeldung, der etwas auslöst. Er braucht eine gültige Signatur und stößt
  nur einen Abruf an; aus seinem Inhalt wird nichts übernommen.
- Abgelehnte Webhook-Aufrufe werden mit IP-Adresse geloggt.
