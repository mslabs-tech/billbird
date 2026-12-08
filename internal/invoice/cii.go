// Package invoice erzeugt die Rechnungsdokumente: PDF und E-Rechnung
// (UN/CEFACT Cross Industry Invoice nach EN 16931, das XML von ZUGFeRD/Factur-X).
package invoice

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"

	"billbird/internal/money"
	"billbird/internal/store"
)

const smallBusinessReason = "Kein Ausweis von Umsatzsteuer, da Kleinunternehmer gemäß § 19 UStG"

// UnitCode übersetzt gängige Einheiten in UN/ECE-Rec-20-Codes.
func UnitCode(u string) string {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u), ".")) {
	case "std", "stunde", "stunden", "h":
		return "HUR"
	case "tag", "tage", "pt", "personentag":
		return "DAY"
	case "monat", "monate", "mon":
		return "MON"
	case "woche", "wochen":
		return "WEE"
	case "jahr", "jahre":
		return "ANN"
	case "km":
		return "KMT"
	case "kg":
		return "KGM"
	case "pauschal", "pausch", "psch":
		return "LS"
	default:
		return "C62" // Stück / Einheit
	}
}

type xw struct{ b bytes.Buffer }

func (w *xw) open(tag string)  { w.b.WriteString("<" + tag + ">") }
func (w *xw) close(tag string) { w.b.WriteString("</" + tag + ">") }
func (w *xw) el(tag, v string) {
	if v == "" {
		return
	}
	w.b.WriteString("<" + tag + ">")
	xml.EscapeText(&w.b, []byte(v))
	w.b.WriteString("</" + tag + ">")
}
func (w *xw) elAttr(tag, attr, av, v string) {
	if v == "" {
		return
	}
	fmt.Fprintf(&w.b, `<%s %s="%s">`, tag, attr, av)
	xml.EscapeText(&w.b, []byte(v))
	w.b.WriteString("</" + tag + ">")
}
func (w *xw) date(tag, d string) {
	if d == "" {
		return
	}
	w.open(tag)
	w.elAttr("udt:DateTimeString", "format", "102", strings.ReplaceAll(d, "-", ""))
	w.close(tag)
}

func amt(c int64) string { return money.Plain(c, 2) }

func pct(bp int64) string {
	s := money.Plain(bp, 2)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

func category(inv *store.Invoice, rate int64) string {
	switch {
	case inv.SmallBusiness:
		return "E"
	case rate == 0:
		// steuerbefreit (E) mit Hinweis oder Nullsatz (Z, z. B. § 12 Abs. 3 UStG)
		if c := inv.ExemptCategory(); c != "" {
			return c
		}
		return "Z"
	default:
		return "S"
	}
}

// BuildCII erzeugt das E-Rechnungs-XML (Profil EN 16931 / ZUGFeRD "COMFORT").
// Stornorechnungen werden als Gutschrift (381) mit positiven Beträgen ausgegeben.
func BuildCII(inv *store.Invoice, s store.Settings) ([]byte, error) {
	sign := int64(1)
	typeCode := "380"
	switch {
	case inv.Kind == "cancellation":
		sign, typeCode = -1, "381"
	case inv.IsDeposit():
		typeCode = "326" // Teilrechnung (UNTDID 1001), in EN 16931 und XRechnung zulässig
	}
	w := &xw{}
	w.b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	w.b.WriteString(`<rsm:CrossIndustryInvoice xmlns:rsm="urn:un:unece:uncefact:data:standard:CrossIndustryInvoice:100" xmlns:ram="urn:un:unece:uncefact:data:standard:ReusableAggregateBusinessInformationEntity:100" xmlns:qdt="urn:un:unece:uncefact:data:standard:QualifiedDataType:100" xmlns:udt="urn:un:unece:uncefact:data:standard:UnqualifiedDataType:100">`)

	w.open("rsm:ExchangedDocumentContext")
	w.open("ram:GuidelineSpecifiedDocumentContextParameter")
	w.el("ram:ID", "urn:cen.eu:en16931:2017")
	w.close("ram:GuidelineSpecifiedDocumentContextParameter")
	w.close("rsm:ExchangedDocumentContext")

	w.open("rsm:ExchangedDocument")
	w.el("ram:ID", inv.Number)
	w.el("ram:TypeCode", typeCode)
	w.date("ram:IssueDateTime", inv.IssueDate)
	if inv.Subject != "" {
		w.open("ram:IncludedNote")
		w.el("ram:Content", inv.Subject)
		w.close("ram:IncludedNote")
	}
	if inv.SmallBusiness {
		w.open("ram:IncludedNote")
		w.el("ram:Content", smallBusinessReason)
		w.el("ram:SubjectCode", "TXD")
		w.close("ram:IncludedNote")
	} else if inv.TaxExemptNote != "" {
		w.open("ram:IncludedNote")
		w.el("ram:Content", inv.TaxExemptNote)
		w.el("ram:SubjectCode", "TXD")
		w.close("ram:IncludedNote")
	}
	if s.Register != "" {
		w.open("ram:IncludedNote")
		w.el("ram:Content", s.Register)
		w.el("ram:SubjectCode", "REG")
		w.close("ram:IncludedNote")
	}
	w.close("rsm:ExchangedDocument")

	w.open("rsm:SupplyChainTradeTransaction")
	for _, it := range inv.Items {
		qty, price := it.QtyMilli*sign, it.PriceCents
		if price < 0 { // Preise dürfen in EN 16931 nicht negativ sein
			qty, price = -qty, -price
		}
		w.open("ram:IncludedSupplyChainTradeLineItem")
		w.open("ram:AssociatedDocumentLineDocument")
		w.el("ram:LineID", fmt.Sprint(it.Pos))
		w.close("ram:AssociatedDocumentLineDocument")
		w.open("ram:SpecifiedTradeProduct")
		w.el("ram:Name", it.Description)
		w.close("ram:SpecifiedTradeProduct")
		w.open("ram:SpecifiedLineTradeAgreement")
		w.open("ram:NetPriceProductTradePrice")
		grossMode := inv.PricesGross && !inv.SmallBusiness
		// Positionsrabatt netto: bei Nettopreisen exakt der Rabatt der Zeile, bei Bruttopreisen aus dem
		// Bruttorabatt herausgerechnet. Zeilennetto (BT-131) = Menge × Nettopreis − Rabatt.
		lineAllow := it.LineDiscount()
		if grossMode {
			lineAllow = money.RoundDiv(lineAllow*10000, 10000+it.RateBP)
		}
		if grossMode && it.QtyMilli != 0 {
			// Nettopreis je Einheit aus dem (verteilten) Zeilennetto vor Rabatt, 4 Nachkommastellen
			w.el("ram:ChargeAmount", money.Plain(abs(money.RoundDiv((it.NetCents+lineAllow)*100*1000, it.QtyMilli)), 4))
		} else {
			w.el("ram:ChargeAmount", amt(price))
		}
		w.close("ram:NetPriceProductTradePrice")
		w.close("ram:SpecifiedLineTradeAgreement")
		w.open("ram:SpecifiedLineTradeDelivery")
		w.elAttr("ram:BilledQuantity", "unitCode", UnitCode(it.Unit), money.Plain(qty, 3))
		w.close("ram:SpecifiedLineTradeDelivery")
		w.open("ram:SpecifiedLineTradeSettlement")
		w.open("ram:ApplicableTradeTax")
		w.el("ram:TypeCode", "VAT")
		w.el("ram:CategoryCode", category(inv, it.RateBP))
		w.el("ram:RateApplicablePercent", pct(it.RateBP))
		w.close("ram:ApplicableTradeTax")
		if it.DiscountBP != 0 && lineAllow != 0 {
			base := int64(0)
			if !grossMode {
				base = money.LineNet(it.QtyMilli, it.PriceCents) * sign
			}
			allowance(w, it.DiscountBP, base, lineAllow*sign, !grossMode, "", 0)
		}
		w.open("ram:SpecifiedTradeSettlementLineMonetarySummation")
		w.el("ram:LineTotalAmount", amt(it.NetCents*sign))
		w.close("ram:SpecifiedTradeSettlementLineMonetarySummation")
		w.close("ram:SpecifiedLineTradeSettlement")
		w.close("ram:IncludedSupplyChainTradeLineItem")
	}

	w.open("ram:ApplicableHeaderTradeAgreement")
	w.el("ram:BuyerReference", inv.CustBuyerRef)
	w.open("ram:SellerTradeParty")
	w.el("ram:Name", s.CompanyName)
	if s.Owner != "" || s.Phone != "" || s.Email != "" {
		w.open("ram:DefinedTradeContact")
		w.el("ram:PersonName", s.Owner)
		if s.Phone != "" {
			w.open("ram:TelephoneUniversalCommunication")
			w.el("ram:CompleteNumber", s.Phone)
			w.close("ram:TelephoneUniversalCommunication")
		}
		if s.Email != "" {
			w.open("ram:EmailURIUniversalCommunication")
			w.el("ram:URIID", s.Email)
			w.close("ram:EmailURIUniversalCommunication")
		}
		w.close("ram:DefinedTradeContact")
	}
	address(w, s.Zip, s.Street, s.City, s.Country)
	if s.Email != "" {
		w.open("ram:URIUniversalCommunication")
		w.elAttr("ram:URIID", "schemeID", "EM", s.Email)
		w.close("ram:URIUniversalCommunication")
	}
	if s.VatID != "" {
		w.open("ram:SpecifiedTaxRegistration")
		w.elAttr("ram:ID", "schemeID", "VA", s.VatID)
		w.close("ram:SpecifiedTaxRegistration")
	}
	if s.TaxNumber != "" {
		w.open("ram:SpecifiedTaxRegistration")
		w.elAttr("ram:ID", "schemeID", "FC", s.TaxNumber)
		w.close("ram:SpecifiedTaxRegistration")
	}
	w.close("ram:SellerTradeParty")
	w.open("ram:BuyerTradeParty")
	w.el("ram:ID", inv.CustNumber)
	w.el("ram:Name", inv.CustName)
	if inv.CustContact != "" {
		w.open("ram:DefinedTradeContact")
		w.el("ram:PersonName", inv.CustContact)
		w.close("ram:DefinedTradeContact")
	}
	address(w, inv.CustZip, inv.CustStreet, inv.CustCity, inv.CustCountry)
	if inv.CustEmail != "" {
		w.open("ram:URIUniversalCommunication")
		w.elAttr("ram:URIID", "schemeID", "EM", inv.CustEmail)
		w.close("ram:URIUniversalCommunication")
	}
	if inv.CustVatID != "" {
		w.open("ram:SpecifiedTaxRegistration")
		w.elAttr("ram:ID", "schemeID", "VA", inv.CustVatID)
		w.close("ram:SpecifiedTaxRegistration")
	}
	w.close("ram:BuyerTradeParty")
	w.close("ram:ApplicableHeaderTradeAgreement")

	w.open("ram:ApplicableHeaderTradeDelivery")
	if inv.ServiceFrom != "" && (inv.ServiceTo == "" || inv.ServiceTo == inv.ServiceFrom) {
		w.open("ram:ActualDeliverySupplyChainEvent")
		w.date("ram:OccurrenceDateTime", inv.ServiceFrom)
		w.close("ram:ActualDeliverySupplyChainEvent")
	}
	w.close("ram:ApplicableHeaderTradeDelivery")

	w.open("ram:ApplicableHeaderTradeSettlement")
	w.el("ram:PaymentReference", inv.Number)
	w.el("ram:InvoiceCurrencyCode", inv.Currency)
	if s.IBAN != "" {
		w.open("ram:SpecifiedTradeSettlementPaymentMeans")
		w.el("ram:TypeCode", "58") // SEPA-Überweisung
		w.open("ram:PayeePartyCreditorFinancialAccount")
		w.el("ram:IBANID", strings.ReplaceAll(s.IBAN, " ", ""))
		w.el("ram:AccountName", s.CompanyName)
		w.close("ram:PayeePartyCreditorFinancialAccount")
		if s.BIC != "" {
			w.open("ram:PayeeSpecifiedCreditorFinancialInstitution")
			w.el("ram:BICID", s.BIC)
			w.close("ram:PayeeSpecifiedCreditorFinancialInstitution")
		}
		w.close("ram:SpecifiedTradeSettlementPaymentMeans")
	}
	for _, g := range inv.TaxGroups() {
		w.open("ram:ApplicableTradeTax")
		w.el("ram:CalculatedAmount", amt(g.Tax*sign))
		w.el("ram:TypeCode", "VAT")
		cat := category(inv, g.RateBP)
		// Befreiungsgrund (BT-120) nur bei E; beim Nullsatz Z ist er nicht erlaubt (BR-Z-10)
		if cat == "E" {
			reason := smallBusinessReason
			if !inv.SmallBusiness {
				reason = inv.TaxExemptNote
			}
			w.el("ram:ExemptionReason", reason)
		}
		w.el("ram:BasisAmount", amt(g.Base*sign))
		w.el("ram:CategoryCode", cat)
		w.el("ram:RateApplicablePercent", pct(g.RateBP))
		w.close("ram:ApplicableTradeTax")
	}
	if inv.ServiceTo != "" && inv.ServiceTo != inv.ServiceFrom {
		w.open("ram:BillingSpecifiedPeriod")
		w.date("ram:StartDateTime", inv.ServiceFrom)
		w.date("ram:EndDateTime", inv.ServiceTo)
		w.close("ram:BillingSpecifiedPeriod")
	}
	// Rabatt auf die Gesamtsumme: je Steuersatz ein Nachlass auf Belegebene (BG-20), netto
	var lineTotal, allowTotal int64
	for _, g := range inv.TaxGroups() {
		lineTotal += g.Lines
		allowTotal += g.Allowance
		if g.Allowance != 0 {
			grossMode := inv.PricesGross && !inv.SmallBusiness
			allowance(w, inv.DiscountBP, g.Lines*sign, g.Allowance*sign, !grossMode, category(inv, g.RateBP), g.RateBP)
		}
	}
	if inv.DueDate != "" {
		w.open("ram:SpecifiedTradePaymentTerms")
		w.el("ram:Description", paymentTerms(inv))
		w.date("ram:DueDateDateTime", inv.DueDate)
		w.close("ram:SpecifiedTradePaymentTerms")
	}
	due := inv.GrossCents * sign
	if inv.PaidAt != "" || inv.Kind == "cancellation" {
		due = 0
	}
	w.open("ram:SpecifiedTradeSettlementHeaderMonetarySummation")
	w.el("ram:LineTotalAmount", amt(lineTotal*sign))
	if allowTotal != 0 {
		w.el("ram:AllowanceTotalAmount", amt(allowTotal*sign))
	}
	w.el("ram:TaxBasisTotalAmount", amt(inv.NetCents*sign))
	w.elAttr("ram:TaxTotalAmount", "currencyID", inv.Currency, amt(inv.TaxCents*sign))
	w.el("ram:GrandTotalAmount", amt(inv.GrossCents*sign))
	if due == 0 && inv.GrossCents != 0 {
		w.el("ram:TotalPrepaidAmount", amt(inv.GrossCents*sign))
	}
	w.el("ram:DuePayableAmount", amt(due))
	w.close("ram:SpecifiedTradeSettlementHeaderMonetarySummation")
	if inv.CancelsNumber != "" {
		w.open("ram:InvoiceReferencedDocument")
		w.el("ram:IssuerAssignedID", inv.CancelsNumber)
		w.date("ram:FormattedIssueDateTime", inv.CancelsDate)
		w.close("ram:InvoiceReferencedDocument")
	}
	w.close("ram:ApplicableHeaderTradeSettlement")
	w.close("rsm:SupplyChainTradeTransaction")
	w.b.WriteString("</rsm:CrossIndustryInvoice>\n")
	return w.b.Bytes(), nil
}

func address(w *xw, zip, street, city, country string) {
	if country == "" {
		country = "DE"
	}
	w.open("ram:PostalTradeAddress")
	w.el("ram:PostcodeCode", zip)
	w.el("ram:LineOne", street)
	w.el("ram:CityName", city)
	w.el("ram:CountryID", strings.ToUpper(country))
	w.close("ram:PostalTradeAddress")
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// allowance schreibt einen Nachlass (Rabatt, UNCL 5189 Code 95). Prozentsatz und Basis nur, wenn der Betrag
// exakt Basis × Prozentsatz (gerundet) ist – bei Bruttopreisen wird der Nettobetrag herausgerechnet und weicht
// davon ab. cat leer = Positionsebene (ohne Steuerkategorie).
func allowance(w *xw, bp, base, amount int64, withPercent bool, cat string, rate int64) {
	w.open("ram:SpecifiedTradeAllowanceCharge")
	w.open("ram:ChargeIndicator")
	w.el("udt:Indicator", "false")
	w.close("ram:ChargeIndicator")
	if withPercent {
		w.el("ram:CalculationPercent", pct(bp))
		w.el("ram:BasisAmount", amt(base))
	}
	w.el("ram:ActualAmount", amt(amount))
	w.el("ram:ReasonCode", "95")
	w.el("ram:Reason", "Rabatt")
	if cat != "" {
		w.open("ram:CategoryTradeTax")
		w.el("ram:TypeCode", "VAT")
		w.el("ram:CategoryCode", cat)
		w.el("ram:RateApplicablePercent", pct(rate))
		w.close("ram:CategoryTradeTax")
	}
	w.close("ram:SpecifiedTradeAllowanceCharge")
}

// paymentTerms ist die Zahlungsbedingung (BT-20). Skonto steht vorn in der maschinenlesbaren Form, wie sie die
// XRechnung festlegt (eine Zeile „#SKONTO#TAGE=n#PROZENT=p.pp#“ mit Zeilenumbruch); Tage zählen ab Rechnungsdatum.
// Danach folgt der Text für Menschen.
func paymentTerms(inv *store.Invoice) string {
	t := "Zahlbar ohne Abzug bis " + germanDate(inv.DueDate)
	if !inv.HasSkonto() || inv.Kind != "invoice" || inv.PaidAt != "" {
		return t
	}
	return fmt.Sprintf("#SKONTO#TAGE=%d#PROZENT=%s#\nBei Zahlung bis %s %s Skonto (%s), sonst zahlbar ohne Abzug bis %s",
		inv.SkontoDays, money.Plain(inv.SkontoBP, 2), germanDate(inv.SkontoDate()), money.Rate(inv.SkontoBP),
		money.EUR(inv.SkontoCents()), germanDate(inv.DueDate))
}
