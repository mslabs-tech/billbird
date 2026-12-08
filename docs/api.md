# API

Mit der API legen andere Programme Rechnungen in Billbird an, z. B. dein Webshop, deine Website oder ein
Abrechnungssystem. Wer über Stripe kassiert, braucht die API oft nicht: die [Stripe-Anbindung](stripe.md) legt
Rechnungen selbst an.

## Zugang

Token unter **Konto → API-Token** erzeugen. Er wird nur einmal angezeigt und in Billbird nur als Hash gespeichert.
Jeder Aufruf braucht den Header:

```
Authorization: Bearer erp_…
```

Ein Token hat dieselben Rechte wie ein angemeldeter Benutzer für die unten genannten Endpunkte. Im
Änderungsprotokoll erscheint er als `api:<Name des Tokens>`. Nach mehreren Aufrufen mit falschem Token sperrt
Billbird die IP-Adresse vorübergehend (`429`).

Anfragen dürfen höchstens 1 MiB groß sein. Alle Antworten sind JSON (außer dem PDF), Fehler haben die Form
`{"error": "…"}`.

## Rechnung anlegen

```http
POST /api/v1/invoices
Content-Type: application/json

{
  "external_ref": "order-4711",
  "customer": {
    "external_ref": "cus_123",
    "name": "Beispiel GmbH", "contact": "Frau Muster", "email": "buchhaltung@beispiel.example",
    "street": "Weg 1", "zip": "12345", "city": "Köln", "country": "DE",
    "vat_id": "", "buyer_ref": ""
  },
  "issue_date": "2026-12-01",
  "service_from": "2026-12-01", "service_to": "2026-12-31",
  "subject": "Abonnement Dezember",
  "items": [
    {"description": "Paket Premium, Dezember", "quantity": 1, "unit": "Monat",
     "unit_price_cents": 4990, "tax_rate": 19}
  ],
  "category": "Abonnements",
  "prices_gross": false,
  "paid_at": "2026-12-01",
  "finalize": true
}
```

| Feld | Pflicht | Bedeutung |
|---|---|---|
| `external_ref` | empfohlen | deine eindeutige ID des Vorgangs (Bestellnummer, ID des PaymentIntents …). Gleiche ID → keine zweite Rechnung, sondern die vorhandene (`200`, `"existing": true`). Bei Zahlung über Stripe die ID des PaymentIntents verwenden, dann ordnet die [Stripe-Anbindung](stripe.md) die Zahlung zu. |
| `customer_id` | eins von beiden | ID eines vorhandenen Kunden in Billbird |
| `customer` | eins von beiden | Kundendaten. Gesucht wird über `customer.external_ref`, dann über `email`; gefunden → Daten werden aktualisiert, sonst neuer Kunde. `name` ist für neue Kunden Pflicht. |
| `issue_date` | nein | Rechnungsdatum `JJJJ-MM-TT`; leer = Tag des Festschreibens |
| `service_from`, `service_to` | nein | Leistungszeitraum; leer = Leistungsdatum gleich Rechnungsdatum |
| `subject` | nein | Betreff |
| `items` | ja | mindestens eine Position |
| `items[].description` | ja | Leistung |
| `items[].quantity` | nein | Menge, höchstens 3 Nachkommastellen; Standard 1 |
| `items[].unit` | nein | Einheit |
| `items[].unit_price_cents` | ja | Einzelpreis in Cent, **netto** (bzw. brutto mit `prices_gross`) |
| `items[].tax_rate` | nein | Steuersatz in Prozent, höchstens 2 Nachkommastellen; Standard aus den Einstellungen. Bei Kleinunternehmern ohne Wirkung. |
| `items[].discount` | nein | Rabatt auf die Position in Prozent (0–100, höchstens 2 Nachkommastellen); siehe [Rabatte](rabatte.md) |
| `category` | nein | Schlüssel oder Name einer Erlöskategorie |
| `discount` | nein | Rabatt auf die Gesamtsumme in Prozent (0–100, höchstens 2 Nachkommastellen), je Steuersatz abgezogen; siehe [Rabatte](rabatte.md) |
| `prices_gross` | nein | `true` = Preise enthalten die Umsatzsteuer; die Steuer wird je Satz herausgerechnet, der Bruttobetrag bleibt centgenau |
| `paid_at` | nein | Zahlungsdatum, wenn schon bezahlt (z. B. per Karte) |
| `finalize` | nein | `true` = sofort festschreiben: Nummer vergeben, PDF und E-Rechnung erzeugen. Sonst bleibt es ein Entwurf. |

Zahlungsbedingungen: Die Rechnung erhält das Skonto des Kunden bzw. die Vorgabe aus den Einstellungen (siehe
[Skonto](skonto.md)), die Fälligkeit ergibt sich beim Festschreiben aus dem Zahlungsziel des Kunden. Mit `paid_at`
bezahlte Rechnungen haben kein Skonto.

Positionen mit `tax_rate` 0 (außer bei Kleinunternehmern) brauchen einen Hinweis auf die Steuerbefreiung; die API
übernimmt dafür die Vorgabe aus *Einstellungen → Steuer* (siehe [Rechtliches](rechtliches.md)). Fehlt sie, bleibt
die Rechnung ein Entwurf und `finalize` antwortet mit `422`.

Unbekannte Felder werden abgelehnt (`400`), damit Tippfehler auffallen. Mengen und Steuersätze mit mehr
Nachkommastellen werden abgelehnt statt gerundet.

Antwort `201`:

```json
{"id": 12, "number": "RE-2026-0012", "status": "paid", "kind": "invoice",
 "issue_date": "2026-12-01", "due_date": "2026-12-15", "paid_at": "2026-12-01",
 "customer_id": 3, "net_cents": 4990, "tax_cents": 948, "gross_cents": 5938,
 "paid_cents": 5938, "open_cents": 0, "skonto_cents": 0, "written_off_cents": 0,
 "external_ref": "order-4711", "pdf_url": "/api/v1/invoices/12/pdf"}
```

`paid_cents` ist die Summe aller Zahlungen, `open_cents` der noch offene Betrag. `paid_at` ist der Tag, an dem die
Rechnung vollständig bezahlt war; bei Teilzahlung bleibt `status` `open`. Eine Rechnung ist auch dann erledigt
(`status` `paid`, `open_cents` 0), wenn der Rest als Skonto abgezogen (`skonto_cents`) oder als
[Forderungsausfall](forderungsausfall.md) ausgebucht wurde (`written_off_cents`, `paid_at` = Tag der Ausbuchung).

Die API verschickt keine E-Mails. Der Versand geht über die Oberfläche oder automatisch über die
[Stripe-Anbindung](stripe.md#einstellungen).

## Weitere Endpunkte

| Aufruf | Wirkung |
|---|---|
| `GET /api/v1/ping` | prüft Token und Erreichbarkeit |
| `GET /api/v1/invoices/{id}` | Rechnung wie oben |
| `GET /api/v1/invoices/{id}/pdf` | PDF der festgeschriebenen Rechnung (Entwurf: `400`) |
| `POST /api/v1/invoices/{id}/paid` | Zahlung erfassen, Body `{"paid_at": "2026-12-05", "amount_cents": 2000}`. Ohne `amount_cents` (oder `0`) wird der noch offene Betrag erfasst, die Rechnung ist dann bezahlt; mit Betrag ist es eine Teilzahlung (höchstens der offene Betrag, sonst `400`). `paid_at` leer = heute. |

## Antwortcodes

| Code | Bedeutung |
|---|---|
| `200` | gelesen bzw. Rechnung mit dieser `external_ref` gibt es schon (`"existing": true`) |
| `201` | angelegt |
| `400` | Eingabe ungültig, Text in `error` |
| `401` | Token fehlt oder ungültig |
| `404` | nicht gefunden |
| `409` | `external_ref` gleichzeitig doppelt angelegt – Aufruf wiederholen, dann kommt `200` |
| `422` | Entwurf angelegt, Festschreiben aber nicht möglich (z. B. Anschrift fehlt bei mehr als 250 € brutto, Firmendaten unvollständig). Die ID steht in `error`; Entwurf in der Oberfläche vervollständigen und festschreiben. |
| `429` | zu viele fehlgeschlagene Anmeldungen von dieser IP-Adresse |
| `500` | interner Fehler (Details im Server-Log) |

## Wiederholen ist sicher

Mit `external_ref` kann ein Aufruf gefahrlos wiederholt werden, z. B. nach einer Zeitüberschreitung: Es entsteht
nie eine zweite Rechnung. Ohne `external_ref` legt jeder Aufruf eine neue Rechnung an.
