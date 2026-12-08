package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"billbird/internal/epc"
	"billbird/internal/money"
	"billbird/internal/store"
)

// Bezahlen im Kundenportal: Zu jeder offenen Rechnung zeigt die Portalseite Bankverbindung, Betrag und
// Verwendungszweck, dazu einen GiroCode und – falls eingerichtet – einen Zahlungslink. Billbird nimmt selbst
// kein Geld entgegen; die Zahlung kommt wie jede andere über den Bankabgleich (bzw. den Zahlungsdienst) herein.

// portalPay sind die Zahlungsangaben einer offenen Rechnung im Portal.
type portalPay struct {
	Transfer   *epc.Transfer // Überweisung (nil ohne gültige IBAN)
	Bank       string
	Cents      int64  // offener Betrag
	URL        string // Zahlungslink ("" = keiner)
	SkontoDate string // letzter Tag für Skonto ("" = kein Skonto mehr möglich)
	SkontoPay  int64  // Zahlbetrag mit Skonto
	SkontoBP   int64
	FeesCents  int64 // angemahnte Mahngebühren (nicht im Betrag enthalten)
}

// portalPayment stellt die Zahlungsangaben zusammen (nil, wenn nichts zu zahlen ist). Die Bankverbindung kommt
// aus den beim Festschreiben gespeicherten Firmendaten – also die, die auch auf der Rechnung steht.
func (s *Server) portalPayment(inv *store.Invoice, settings store.Settings) *portalPay {
	if inv.Kind != "invoice" || inv.Status != "open" || inv.IsDraft() {
		return nil
	}
	open := inv.OpenCents()
	if open <= 0 {
		return nil
	}
	seller := inv.Seller(settings)
	p := &portalPay{Cents: open, Bank: seller.BankName, URL: PaymentLink(settings.PaymentURL, inv.Number, open)}
	if iban := strings.ToUpper(strings.ReplaceAll(seller.IBAN, " ", "")); store.ValidIBAN(iban) {
		t := epc.Transfer{Name: seller.CompanyName, IBAN: iban, BIC: seller.BIC, Cents: open, Reference: inv.Number}
		if _, err := epc.Payload(t); err == nil {
			p.Transfer = &t
		}
	}
	// Skonto nur, solange noch nichts gezahlt ist und die Frist läuft (Teilzahlungen rechnet der Kunde selbst)
	if d := inv.SkontoDate(); d != "" && inv.PaidCents == 0 && store.Today() <= d {
		p.SkontoDate, p.SkontoPay, p.SkontoBP = d, inv.SkontoPayCents(), inv.SkontoBP
	}
	if ds, err := s.st.Dunnings(inv.ID); err == nil {
		for _, d := range ds {
			if f := d.FeesCents(); f > p.FeesCents {
				p.FeesCents = f
			}
		}
	}
	if p.Transfer == nil && p.URL == "" {
		return nil
	}
	return p
}

// PaymentLink setzt Rechnungsnummer und Betrag in die Vorlage des Zahlungslinks ein: {nummer}, {betrag}
// (z. B. 119.00) und {cent} (z. B. 11900), jeweils URL-kodiert. Leere Vorlage = kein Link.
func PaymentLink(tpl, number string, cents int64) string {
	if tpl == "" {
		return ""
	}
	return strings.NewReplacer(
		"{nummer}", url.QueryEscape(number),
		"{betrag}", money.Plain(cents, 2),
		"{cent}", strconv.FormatInt(cents, 10),
	).Replace(tpl)
}

// paymentURLError prüft die Vorlage des Zahlungslinks ("" = in Ordnung).
func paymentURLError(tpl string) string {
	if tpl == "" {
		return ""
	}
	if len(tpl) > 500 {
		return "Zahlungslink: höchstens 500 Zeichen."
	}
	u, err := url.Parse(PaymentLink(tpl, "RE-2026-0001", 11900))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.ContainsAny(tpl, " \t\r\n\"'<>") {
		return "Zahlungslink: bitte eine vollständige Adresse mit https:// angeben (Platzhalter {nummer}, {betrag}, {cent})."
	}
	return ""
}

// portalGiroCode liefert den GiroCode einer offenen Rechnung des Links als PNG.
func (s *Server) portalGiroCode(w http.ResponseWriter, inv *store.Invoice) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	p := s.portalPayment(inv, settings)
	if p == nil || p.Transfer == nil {
		return store.ErrNotFound
	}
	png, err := epc.PNG(*p.Transfer)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	_, err = w.Write(png)
	return err
}
