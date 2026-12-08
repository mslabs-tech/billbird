package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"billbird/internal/money"
	"billbird/internal/store"
)

// JSON-API für andere Systeme (z. B. Webshop oder Website, die Rechnungen anlegen).
// Authentifizierung: "Authorization: Bearer erp_..." (Token unter Konto anlegen).

type apiHandler func(w http.ResponseWriter, r *http.Request, actor string) error

func (s *Server) apiRoutes(m *http.ServeMux) {
	m.Handle("GET /api/v1/ping", s.api(func(w http.ResponseWriter, r *http.Request, actor string) error {
		return writeJSON(w, 200, map[string]string{"status": "ok", "token": actor})
	}))
	m.Handle("POST /api/v1/invoices", s.api(s.apiCreateInvoice))
	m.Handle("GET /api/v1/invoices/{id}", s.api(s.apiGetInvoice))
	m.Handle("GET /api/v1/invoices/{id}/pdf", s.api(s.apiInvoicePDF))
	m.Handle("POST /api/v1/invoices/{id}/paid", s.api(s.apiInvoicePaid))
	m.Handle("GET /api/v1/projects", s.api(s.apiProjects))
	m.Handle("POST /api/v1/projects", s.api(s.apiCreateProject))
	m.Handle("GET /api/v1/projects/{id}", s.api(s.apiGetProject))
	m.Handle("GET /api/v1/projects/{id}/times", s.api(s.apiProjectTimes))
	m.Handle("POST /api/v1/projects/{id}/times", s.api(s.apiCreateTime))
}

func (s *Server) api(h apiHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := s.clientIP(r)
		if s.limiter.blocked(ip, "") {
			writeJSON(w, http.StatusTooManyRequests, apiErr("zu viele fehlgeschlagene Anfragen"))
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		var tok *store.APIToken
		var err error
		if ok && token != "" {
			tok, err = s.st.APITokenByHash(hashToken(strings.TrimSpace(token)))
		}
		if !ok || token == "" || err != nil {
			s.limiter.fail(ip, "")
			writeJSON(w, http.StatusUnauthorized, apiErr("ungültiges oder fehlendes API-Token"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		w.Header().Set("Cache-Control", "no-store")
		if err := h(w, r, "api:"+tok.Name); err != nil {
			var he httpError
			switch {
			case errors.As(err, &he):
				writeJSON(w, he.status, apiErr(he.msg))
			case errors.As(err, new(store.ValidationError)):
				writeJSON(w, 400, apiErr(err.Error()))
			case errors.Is(err, store.ErrNotFound):
				writeJSON(w, 404, apiErr("nicht gefunden"))
			default:
				slog.Error("api", "path", r.URL.Path, "err", err)
				writeJSON(w, 500, apiErr("interner Fehler"))
			}
		}
	})
}

func apiErr(msg string) map[string]string { return map[string]string{"error": msg} }

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

type apiCustomer struct {
	ExternalRef string `json:"external_ref"`
	Name        string `json:"name"`
	Contact     string `json:"contact"`
	Street      string `json:"street"`
	Zip         string `json:"zip"`
	City        string `json:"city"`
	Country     string `json:"country"`
	Email       string `json:"email"`
	VatID       string `json:"vat_id"`
	BuyerRef    string `json:"buyer_ref"`
}

type apiItem struct {
	Description    string      `json:"description"`
	Quantity       json.Number `json:"quantity"` // exakt als Dezimalzahl gelesen, nie als float
	Unit           string      `json:"unit"`
	UnitPriceCents int64       `json:"unit_price_cents"` // netto
	TaxRate        json.Number `json:"tax_rate"`         // Prozent, Standard aus Einstellungen
	Discount       json.Number `json:"discount"`         // Positionsrabatt in Prozent, optional
}

type apiInvoiceReq struct {
	ExternalRef string       `json:"external_ref"` // eindeutige ID des Vorgangs (z. B. PaymentIntent); macht den Aufruf idempotent
	CustomerID  int64        `json:"customer_id"`
	Customer    *apiCustomer `json:"customer"`
	IssueDate   string       `json:"issue_date"`
	ServiceFrom string       `json:"service_from"`
	ServiceTo   string       `json:"service_to"`
	Subject     string       `json:"subject"`
	Items       []apiItem    `json:"items"`
	PaidAt      string       `json:"paid_at"`      // bereits bezahlt (z. B. per Karte über Stripe)
	Finalize    bool         `json:"finalize"`     // sofort festschreiben und Nummer vergeben
	Category    string       `json:"category"`     // Schlüssel oder Name einer Erlöskategorie (leer = wie bisher beim Kunden)
	PricesGross bool         `json:"prices_gross"` // unit_price_cents inkl. USt (Steuer wird herausgerechnet)
	Discount    json.Number  `json:"discount"`     // Rabatt auf die Gesamtsumme in Prozent, optional
}

type apiInvoiceResp struct {
	ID          int64  `json:"id"`
	Number      string `json:"number"`
	Status      string `json:"status"`
	Kind        string `json:"kind"`
	DocType     string `json:"doc_type"` // "" Rechnung, deposit Abschlagsrechnung, final Schlussrechnung
	IssueDate   string `json:"issue_date"`
	DueDate     string `json:"due_date"`
	PaidAt      string `json:"paid_at"`
	CustomerID  int64  `json:"customer_id"`
	NetCents    int64  `json:"net_cents"`
	TaxCents    int64  `json:"tax_cents"`
	GrossCents  int64  `json:"gross_cents"`
	PaidCents   int64  `json:"paid_cents"`        // Summe der Zahlungen (Teilzahlungen)
	OpenCents   int64  `json:"open_cents"`        // noch offen
	SkontoCents int64  `json:"skonto_cents"`      // als Skonto abgezogen
	WrittenOff  int64  `json:"written_off_cents"` // als Forderungsausfall ausgebucht
	ExternalRef string `json:"external_ref"`
	PDFURL      string `json:"pdf_url,omitempty"`
	Existing    bool   `json:"existing,omitempty"`
}

func toResp(inv *store.Invoice) apiInvoiceResp {
	r := apiInvoiceResp{ID: inv.ID, Number: inv.Number, Status: inv.Status, Kind: inv.Kind, DocType: inv.DocType, IssueDate: inv.IssueDate, DueDate: inv.DueDate,
		PaidAt: inv.PaidAt, CustomerID: inv.CustomerID, NetCents: inv.NetCents, TaxCents: inv.TaxCents, GrossCents: inv.GrossCents, ExternalRef: inv.ExternalRef,
		PaidCents: inv.PaidCents, OpenCents: inv.OpenCents(), SkontoCents: inv.SkontoTakenCents, WrittenOff: inv.WrittenOffCents}
	if !inv.IsDraft() {
		r.PDFURL = fmt.Sprintf("/api/v1/invoices/%d/pdf", inv.ID)
	}
	return r
}

func (s *Server) apiResolveCustomer(req *apiInvoiceReq, actor string) (*store.Customer, error) {
	if req.CustomerID > 0 {
		return s.st.Customer(req.CustomerID)
	}
	ac := req.Customer
	if ac == nil {
		return nil, badRequest("customer_id oder customer angeben")
	}
	if ac.ExternalRef != "" {
		if c, err := s.st.CustomerByExternalRef(ac.ExternalRef); err == nil {
			return s.apiUpdateCustomer(c, ac)
		}
	}
	if ac.Email != "" {
		if c, err := s.st.CustomerByEmail(ac.Email); err == nil && (c.ExternalRef == "" || c.ExternalRef == ac.ExternalRef) {
			if c.ExternalRef == "" {
				c.ExternalRef = ac.ExternalRef
			}
			return s.apiUpdateCustomer(c, ac)
		}
	}
	if strings.TrimSpace(ac.Name) == "" {
		return nil, badRequest("customer.name fehlt")
	}
	c := &store.Customer{}
	fillCustomer(c, ac)
	c.ExternalRef = ac.ExternalRef
	if err := s.st.CreateCustomer(c); err != nil {
		return nil, err
	}
	s.st.Audit(actor, "kunde angelegt", "customer", c.ID, c.Name)
	return c, nil
}

// apiUpdateCustomer übernimmt geänderte Adressdaten (Stripe ist dafür führend).
func (s *Server) apiUpdateCustomer(c *store.Customer, ac *apiCustomer) (*store.Customer, error) {
	if ac.Name == "" {
		return c, nil
	}
	fillCustomer(c, ac)
	return c, s.st.UpdateCustomer(c)
}

func fillCustomer(c *store.Customer, ac *apiCustomer) {
	set := func(dst *string, v string) {
		if v = strings.TrimSpace(v); v != "" {
			*dst = v
		}
	}
	set(&c.Name, ac.Name)
	set(&c.Contact, ac.Contact)
	set(&c.Street, ac.Street)
	set(&c.Zip, ac.Zip)
	set(&c.City, ac.City)
	set(&c.Country, strings.ToUpper(ac.Country))
	set(&c.Email, ac.Email)
	set(&c.VatID, ac.VatID)
	set(&c.BuyerRef, ac.BuyerRef)
}

func (s *Server) apiCreateInvoice(w http.ResponseWriter, r *http.Request, actor string) error {
	var req apiInvoiceReq
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return badRequest("JSON ungültig: " + err.Error())
	}
	if req.ExternalRef != "" {
		if inv, err := s.st.InvoiceByExternalRef(req.ExternalRef); err == nil {
			resp := toResp(inv)
			resp.Existing = true
			return writeJSON(w, http.StatusOK, resp)
		}
	}
	if len(req.Items) == 0 {
		return badRequest("items fehlt")
	}
	for _, d := range []string{req.IssueDate, req.ServiceFrom, req.ServiceTo, req.PaidAt} {
		if d != "" && !validDate(d) {
			return badRequest("Datum muss YYYY-MM-DD sein: " + d)
		}
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	c, err := s.apiResolveCustomer(&req, actor)
	if err != nil {
		return err
	}
	inv := s.newDraft(settings)
	inv.PricesGross = req.PricesGross && !settings.SmallBusiness
	inv.ApplyCustomer(c)
	inv.ApplyTerms(store.TermsFor(c, settings))
	inv.Source, inv.ExternalRef = "api", req.ExternalRef
	inv.IssueDate, inv.ServiceFrom, inv.ServiceTo = req.IssueDate, req.ServiceFrom, req.ServiceTo
	inv.Subject, inv.PaidAt = req.Subject, req.PaidAt
	if inv.Category, err = s.apiCategory(req.Category, c.ID); err != nil {
		return err
	}
	if req.PaidAt != "" {
		inv.Closing = settings.ClosingPaid
	}
	for i, it := range req.Items {
		if strings.TrimSpace(it.Description) == "" {
			return badRequest(fmt.Sprintf("items[%d].description fehlt", i))
		}
		qty := int64(1000)
		if it.Quantity != "" {
			var err error
			if qty, err = money.ParseDecimalExact(it.Quantity.String(), 3); err != nil || qty == 0 {
				return badRequest(fmt.Sprintf("items[%d].quantity ungültig", i))
			}
		}
		rate := settings.DefaultTaxRateBP
		if it.TaxRate != "" {
			var err error
			if rate, err = money.ParseDecimalExact(it.TaxRate.String(), 2); err != nil || rate < 0 || rate > 10000 {
				return badRequest(fmt.Sprintf("items[%d].tax_rate ungültig", i))
			}
		}
		var disc int64
		if it.Discount != "" {
			var err error
			if disc, err = money.ParseDecimalExact(it.Discount.String(), 2); err != nil || disc < 0 || disc > 10000 {
				return badRequest(fmt.Sprintf("items[%d].discount ungültig (0 bis 100, höchstens 2 Nachkommastellen)", i))
			}
		}
		inv.Items = append(inv.Items, store.Item{
			Description: it.Description, QtyMilli: qty, Unit: it.Unit, PriceCents: it.UnitPriceCents, RateBP: rate, DiscountBP: disc,
		})
	}
	if req.Discount != "" {
		var err error
		if inv.DiscountBP, err = money.ParseDecimalExact(req.Discount.String(), 2); err != nil || inv.DiscountBP < 0 || inv.DiscountBP > 10000 {
			return badRequest("discount ungültig (0 bis 100, höchstens 2 Nachkommastellen)")
		}
	}
	if err := s.st.CreateDraft(inv); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") && req.ExternalRef != "" {
			return httpError{409, "external_ref existiert bereits"}
		}
		return err
	}
	s.st.Audit(actor, "entwurf per api", "invoice", inv.ID, req.ExternalRef)
	if req.Finalize {
		fin, err := s.finalize(inv.ID, actor)
		if err != nil {
			return httpError{422, "Entwurf angelegt (id " + fmt.Sprint(inv.ID) + "), Festschreiben fehlgeschlagen: " + err.Error()}
		}
		inv = fin
	}
	return writeJSON(w, http.StatusCreated, toResp(inv))
}

func (s *Server) apiGetInvoice(w http.ResponseWriter, r *http.Request, actor string) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, toResp(inv))
}

func (s *Server) apiInvoicePDF(w http.ResponseWriter, r *http.Request, actor string) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	pdf, _, err := s.st.Documents(id)
	if err != nil {
		return badRequest("Rechnung ist noch nicht festgeschrieben")
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, safeFilename(inv.Number)))
	_, err = w.Write(pdf)
	return err
}

func (s *Server) apiInvoicePaid(w http.ResponseWriter, r *http.Request, actor string) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var req struct {
		PaidAt      string `json:"paid_at"`
		AmountCents int64  `json:"amount_cents"` // optional: Teilzahlung; 0 = offener Restbetrag
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return badRequest("JSON ungültig")
	}
	if req.PaidAt == "" {
		req.PaidAt = store.Today()
	}
	if !validDate(req.PaidAt) {
		return badRequest("paid_at muss YYYY-MM-DD sein")
	}
	if req.AmountCents != 0 {
		p, err := s.st.AddPayment(id, req.PaidAt, req.AmountCents, 0, "api", "")
		if err != nil {
			return badRequest(err.Error())
		}
		s.st.Audit(actor, "zahlung per api", "invoice", id, p.String())
	} else {
		if err := s.st.SetPaid(id, req.PaidAt); err != nil {
			return badRequest(err.Error())
		}
		s.st.Audit(actor, "zahlungsstatus per api", "invoice", id, req.PaidAt)
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	return writeJSON(w, 200, toResp(inv))
}

// apiCategory löst eine Erlöskategorie über Schlüssel oder Namen auf.
func (s *Server) apiCategory(v string, customerID int64) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return s.st.CustomerCategory(customerID), nil
	}
	list, err := s.st.Categories("income")
	if err != nil {
		return "", err
	}
	for _, c := range list {
		if c.PosKey == store.PosRevenue && (c.Key == v || strings.EqualFold(c.Label, v)) {
			return c.Key, nil
		}
	}
	return "", badRequest("unbekannte Kategorie: " + v)
}
