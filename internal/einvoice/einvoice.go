// Package einvoice liest eingehende E-Rechnungen: UN/CEFACT CII (ZUGFeRD,
// Factur-X, XRechnung-CII) und OASIS UBL (XRechnung-UBL), als XML oder als
// PDF mit eingebettetem XML.
package einvoice

import (
	"bytes"
	"compress/zlib"
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"billbird/internal/money"
)

type Line struct {
	Name     string
	Quantity string
	Unit     string
	NetCents int64
	RatePct  string
}

type TaxGroup struct {
	Category  string
	RatePct   string
	BaseCents int64
	TaxCents  int64
}

// Invoice enthält die für die Buchhaltung wichtigen Daten einer E-Rechnung.
type Invoice struct {
	Format        string // CII | UBL
	Number        string
	TypeCode      string
	CreditNote    bool
	IssueDate     string // YYYY-MM-DD
	DueDate       string
	ServiceFrom   string
	ServiceTo     string
	Currency      string
	SellerName    string
	SellerVatID   string
	SellerTaxNo   string
	SellerAddress string
	BuyerName     string
	BuyerRef      string
	IBAN          string
	PaymentRef    string
	PaymentTerms  string
	Notes         []string
	Lines         []Line
	Taxes         []TaxGroup
	NetCents      int64
	TaxCents      int64
	GrossCents    int64
	PayableCents  int64
}

var ErrNotEInvoice = errors.New("keine E-Rechnung erkannt")

// Parse liest XML oder ein PDF mit eingebetteter E-Rechnung.
func Parse(data []byte) (*Invoice, []byte, error) {
	x := data
	if bytes.HasPrefix(data, []byte("%PDF")) {
		var ok bool
		if x, ok = FromPDF(data); !ok {
			return nil, nil, ErrNotEInvoice
		}
	}
	inv, err := ParseXML(x)
	return inv, x, err
}

func ParseXML(data []byte) (*Invoice, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, ErrNotEInvoice
		}
		if se, ok := tok.(xml.StartElement); ok {
			switch se.Name.Local {
			case "CrossIndustryInvoice":
				return parseCII(data)
			case "Invoice", "CreditNote":
				return parseUBL(data)
			default:
				return nil, ErrNotEInvoice
			}
		}
	}
}

func amount(s string) int64 {
	v, err := money.ParseDecimal(strings.TrimSpace(s), 2)
	if err != nil {
		return 0
	}
	return v
}

func date102(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 8 {
		return s[:4] + "-" + s[4:6] + "-" + s[6:]
	}
	if len(s) >= 10 {
		return s[:10]
	}
	return s
}

type idWithScheme struct {
	Value  string `xml:",chardata"`
	Scheme string `xml:"schemeID,attr"`
}

type currencyAmount struct {
	Value    string `xml:",chardata"`
	Currency string `xml:"currencyID,attr"`
}

type ciiParty struct {
	Name    string         `xml:"Name"`
	TaxRegs []idWithScheme `xml:"SpecifiedTaxRegistration>ID"`
	Zip     string         `xml:"PostalTradeAddress>PostcodeCode"`
	Street  string         `xml:"PostalTradeAddress>LineOne"`
	City    string         `xml:"PostalTradeAddress>CityName"`
	Country string         `xml:"PostalTradeAddress>CountryID"`
}

type ciiDoc struct {
	ID        string   `xml:"ExchangedDocument>ID"`
	TypeCode  string   `xml:"ExchangedDocument>TypeCode"`
	IssueDate string   `xml:"ExchangedDocument>IssueDateTime>DateTimeString"`
	Notes     []string `xml:"ExchangedDocument>IncludedNote>Content"`
	Trade     struct {
		Lines []struct {
			Name string `xml:"SpecifiedTradeProduct>Name"`
			Qty  struct {
				Value string `xml:",chardata"`
				Unit  string `xml:"unitCode,attr"`
			} `xml:"SpecifiedLineTradeDelivery>BilledQuantity"`
			Rate string `xml:"SpecifiedLineTradeSettlement>ApplicableTradeTax>RateApplicablePercent"`
			Net  string `xml:"SpecifiedLineTradeSettlement>SpecifiedTradeSettlementLineMonetarySummation>LineTotalAmount"`
		} `xml:"IncludedSupplyChainTradeLineItem"`
		BuyerRef    string   `xml:"ApplicableHeaderTradeAgreement>BuyerReference"`
		Seller      ciiParty `xml:"ApplicableHeaderTradeAgreement>SellerTradeParty"`
		Buyer       ciiParty `xml:"ApplicableHeaderTradeAgreement>BuyerTradeParty"`
		Delivery    string   `xml:"ApplicableHeaderTradeDelivery>ActualDeliverySupplyChainEvent>OccurrenceDateTime>DateTimeString"`
		Currency    string   `xml:"ApplicableHeaderTradeSettlement>InvoiceCurrencyCode"`
		PaymentRef  string   `xml:"ApplicableHeaderTradeSettlement>PaymentReference"`
		IBAN        []string `xml:"ApplicableHeaderTradeSettlement>SpecifiedTradeSettlementPaymentMeans>PayeePartyCreditorFinancialAccount>IBANID"`
		PeriodStart string   `xml:"ApplicableHeaderTradeSettlement>BillingSpecifiedPeriod>StartDateTime>DateTimeString"`
		PeriodEnd   string   `xml:"ApplicableHeaderTradeSettlement>BillingSpecifiedPeriod>EndDateTime>DateTimeString"`
		Taxes       []struct {
			Calc     string `xml:"CalculatedAmount"`
			Basis    string `xml:"BasisAmount"`
			Category string `xml:"CategoryCode"`
			Rate     string `xml:"RateApplicablePercent"`
		} `xml:"ApplicableHeaderTradeSettlement>ApplicableTradeTax"`
		Terms []struct {
			Description string `xml:"Description"`
			Due         string `xml:"DueDateDateTime>DateTimeString"`
		} `xml:"ApplicableHeaderTradeSettlement>SpecifiedTradePaymentTerms"`
		Sum struct {
			LineTotal string           `xml:"LineTotalAmount"`
			TaxBasis  string           `xml:"TaxBasisTotalAmount"`
			TaxTotal  []currencyAmount `xml:"TaxTotalAmount"`
			Grand     string           `xml:"GrandTotalAmount"`
			Due       string           `xml:"DuePayableAmount"`
		} `xml:"ApplicableHeaderTradeSettlement>SpecifiedTradeSettlementHeaderMonetarySummation"`
	} `xml:"SupplyChainTradeTransaction"`
}

func parseCII(data []byte) (*Invoice, error) {
	var d ciiDoc
	if err := xml.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	t := d.Trade
	inv := &Invoice{
		Format: "CII", Number: strings.TrimSpace(d.ID), TypeCode: d.TypeCode, IssueDate: date102(d.IssueDate),
		Currency: t.Currency, SellerName: t.Seller.Name, BuyerName: t.Buyer.Name, BuyerRef: t.BuyerRef,
		PaymentRef: t.PaymentRef, Notes: d.Notes,
		ServiceFrom: date102(firstNonEmpty(t.PeriodStart, t.Delivery)), ServiceTo: date102(t.PeriodEnd),
		NetCents: amount(t.Sum.TaxBasis), GrossCents: amount(t.Sum.Grand), PayableCents: amount(t.Sum.Due),
	}
	inv.SellerAddress = joinNonEmpty(", ", t.Seller.Street, strings.TrimSpace(t.Seller.Zip+" "+t.Seller.City), t.Seller.Country)
	for _, r := range t.Seller.TaxRegs {
		switch r.Scheme {
		case "VA":
			inv.SellerVatID = strings.TrimSpace(r.Value)
		case "FC":
			inv.SellerTaxNo = strings.TrimSpace(r.Value)
		}
	}
	if len(t.IBAN) > 0 {
		inv.IBAN = strings.ReplaceAll(t.IBAN[0], " ", "")
	}
	for _, tm := range t.Terms {
		if tm.Due != "" && inv.DueDate == "" {
			inv.DueDate = date102(tm.Due)
		}
		if tm.Description != "" {
			inv.PaymentTerms = tm.Description
		}
	}
	for _, tt := range t.Sum.TaxTotal {
		if tt.Currency == "" || tt.Currency == inv.Currency {
			inv.TaxCents = amount(tt.Value)
			break
		}
	}
	for _, x := range t.Taxes {
		inv.Taxes = append(inv.Taxes, TaxGroup{Category: x.Category, RatePct: x.Rate, BaseCents: amount(x.Basis), TaxCents: amount(x.Calc)})
	}
	for _, l := range t.Lines {
		inv.Lines = append(inv.Lines, Line{Name: l.Name, Quantity: l.Qty.Value, Unit: l.Qty.Unit, NetCents: amount(l.Net), RatePct: l.Rate})
	}
	if inv.NetCents == 0 && inv.GrossCents != 0 {
		inv.NetCents = inv.GrossCents - inv.TaxCents
	}
	finish(inv)
	return inv, nil
}

type ublParty struct {
	RegName string `xml:"Party>PartyLegalEntity>RegistrationName"`
	Name    string `xml:"Party>PartyName>Name"`
	TaxIDs  []struct {
		ID     string `xml:"CompanyID"`
		Scheme string `xml:"TaxScheme>ID"`
	} `xml:"Party>PartyTaxScheme"`
	Street  string `xml:"Party>PostalAddress>StreetName"`
	Zip     string `xml:"Party>PostalAddress>PostalZone"`
	City    string `xml:"Party>PostalAddress>CityName"`
	Country string `xml:"Party>PostalAddress>Country>IdentificationCode"`
}

type ublDoc struct {
	XMLName     xml.Name
	ID          string   `xml:"ID"`
	IssueDate   string   `xml:"IssueDate"`
	DueDate     string   `xml:"DueDate"`
	TypeCode    string   `xml:"InvoiceTypeCode"`
	CNTypeCode  string   `xml:"CreditNoteTypeCode"`
	Notes       []string `xml:"Note"`
	Currency    string   `xml:"DocumentCurrencyCode"`
	BuyerRef    string   `xml:"BuyerReference"`
	PeriodStart string   `xml:"InvoicePeriod>StartDate"`
	PeriodEnd   string   `xml:"InvoicePeriod>EndDate"`
	Supplier    ublParty `xml:"AccountingSupplierParty"`
	Customer    ublParty `xml:"AccountingCustomerParty"`
	Delivery    string   `xml:"Delivery>ActualDeliveryDate"`
	Payment     []struct {
		IBAN string `xml:"PayeeFinancialAccount>ID"`
		Ref  string `xml:"PaymentID"`
	} `xml:"PaymentMeans"`
	Terms    string `xml:"PaymentTerms>Note"`
	TaxTotal []struct {
		Amount    currencyAmount `xml:"TaxAmount"`
		Subtotals []struct {
			Taxable  string `xml:"TaxableAmount"`
			Tax      string `xml:"TaxAmount"`
			Category string `xml:"TaxCategory>ID"`
			Percent  string `xml:"TaxCategory>Percent"`
		} `xml:"TaxSubtotal"`
	} `xml:"TaxTotal"`
	TaxExclusive string    `xml:"LegalMonetaryTotal>TaxExclusiveAmount"`
	TaxInclusive string    `xml:"LegalMonetaryTotal>TaxInclusiveAmount"`
	Payable      string    `xml:"LegalMonetaryTotal>PayableAmount"`
	Lines        []ublLine `xml:"InvoiceLine"`
	CNLines      []ublLine `xml:"CreditNoteLine"`
}

type ublLine struct {
	Qty struct {
		Value string `xml:",chardata"`
		Unit  string `xml:"unitCode,attr"`
	} `xml:"InvoicedQuantity"`
	CNQty struct {
		Value string `xml:",chardata"`
		Unit  string `xml:"unitCode,attr"`
	} `xml:"CreditedQuantity"`
	Net     string `xml:"LineExtensionAmount"`
	Name    string `xml:"Item>Name"`
	Percent string `xml:"Item>ClassifiedTaxCategory>Percent"`
}

func parseUBL(data []byte) (*Invoice, error) {
	var d ublDoc
	if err := xml.Unmarshal(data, &d); err != nil {
		return nil, err
	}
	inv := &Invoice{
		Format: "UBL", Number: strings.TrimSpace(d.ID), TypeCode: firstNonEmpty(d.TypeCode, d.CNTypeCode),
		IssueDate: date102(d.IssueDate), DueDate: date102(d.DueDate), Currency: d.Currency, BuyerRef: d.BuyerRef,
		ServiceFrom: date102(firstNonEmpty(d.PeriodStart, d.Delivery)), ServiceTo: date102(d.PeriodEnd),
		SellerName: firstNonEmpty(d.Supplier.RegName, d.Supplier.Name), BuyerName: firstNonEmpty(d.Customer.RegName, d.Customer.Name),
		PaymentTerms: d.Terms, Notes: d.Notes,
		NetCents: amount(d.TaxExclusive), GrossCents: amount(d.TaxInclusive), PayableCents: amount(d.Payable),
	}
	if d.XMLName.Local == "CreditNote" && inv.TypeCode == "" {
		inv.TypeCode = "381"
	}
	inv.SellerAddress = joinNonEmpty(", ", d.Supplier.Street, strings.TrimSpace(d.Supplier.Zip+" "+d.Supplier.City), d.Supplier.Country)
	for _, t := range d.Supplier.TaxIDs {
		if strings.EqualFold(t.Scheme, "VAT") {
			inv.SellerVatID = t.ID
		} else if inv.SellerTaxNo == "" {
			inv.SellerTaxNo = t.ID
		}
	}
	for _, p := range d.Payment {
		if p.IBAN != "" && inv.IBAN == "" {
			inv.IBAN = strings.ReplaceAll(p.IBAN, " ", "")
		}
		if p.Ref != "" {
			inv.PaymentRef = p.Ref
		}
	}
	for _, tt := range d.TaxTotal {
		if tt.Amount.Currency == "" || tt.Amount.Currency == inv.Currency {
			inv.TaxCents = amount(tt.Amount.Value)
			for _, st := range tt.Subtotals {
				inv.Taxes = append(inv.Taxes, TaxGroup{Category: st.Category, RatePct: st.Percent, BaseCents: amount(st.Taxable), TaxCents: amount(st.Tax)})
			}
			break
		}
	}
	for _, l := range append(d.Lines, d.CNLines...) {
		q, u := l.Qty.Value, l.Qty.Unit
		if q == "" {
			q, u = l.CNQty.Value, l.CNQty.Unit
		}
		inv.Lines = append(inv.Lines, Line{Name: l.Name, Quantity: q, Unit: u, NetCents: amount(l.Net), RatePct: l.Percent})
	}
	finish(inv)
	return inv, nil
}

func finish(inv *Invoice) {
	switch inv.TypeCode {
	case "381", "261", "262", "296", "308", "396", "420", "458", "532":
		inv.CreditNote = true
	}
	if inv.Currency == "" {
		inv.Currency = "EUR"
	}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return strings.Join(out, sep)
}

// FromPDF sucht in einem PDF nach einem eingebetteten E-Rechnungs-XML
// (ZUGFeRD/Factur-X). Durchsucht werden alle Datenströme, komprimiert oder nicht.
func FromPDF(pdf []byte) ([]byte, bool) {
	rest := pdf
	for {
		i := bytes.Index(rest, []byte("stream"))
		if i < 0 {
			return nil, false
		}
		start := i + len("stream")
		// "endstream" überspringen
		if i >= 3 && bytes.HasSuffix(rest[:i], []byte("end")) {
			rest = rest[start:]
			continue
		}
		if start < len(rest) && rest[start] == '\r' {
			start++
		}
		if start < len(rest) && rest[start] == '\n' {
			start++
		}
		end := bytes.Index(rest[start:], []byte("endstream"))
		if end < 0 {
			return nil, false
		}
		chunk := rest[start : start+end]
		if x := candidate(chunk); x != nil {
			return x, true
		}
		if zr, err := zlib.NewReader(bytes.NewReader(chunk)); err == nil {
			out, err := io.ReadAll(io.LimitReader(zr, 10<<20))
			zr.Close()
			if (err == nil || len(out) > 0) && candidate(out) != nil {
				return candidate(out), true
			}
		}
		rest = rest[start+end+len("endstream"):]
	}
}

func candidate(b []byte) []byte {
	t := bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	if !bytes.HasPrefix(t, []byte("<")) {
		return nil
	}
	head := t
	if len(head) > 4000 {
		head = head[:4000]
	}
	if bytes.Contains(head, []byte("CrossIndustryInvoice")) || bytes.Contains(head, []byte("urn:oasis:names:specification:ubl:schema:xsd:Invoice")) ||
		bytes.Contains(head, []byte("urn:oasis:names:specification:ubl:schema:xsd:CreditNote")) {
		return t
	}
	return nil
}
