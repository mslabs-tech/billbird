package store

import (
	"errors"
	"testing"
	"time"
)

// Zwei Kunden: Dokumente des einen dürfen über Links des anderen nie erscheinen.
func TestPortalLinks(t *testing.T) {
	st := invoiceStore(t, false)
	a := &Customer{Name: "Kunde A", Street: "Weg 1", Zip: "10115", City: "Berlin", Country: "DE"}
	b := &Customer{Name: "Kunde B", Street: "Weg 2", Zip: "10115", City: "Berlin", Country: "DE"}
	if err := st.CreateCustomer(a); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateCustomer(b); err != nil {
		t.Fatal(err)
	}
	mk := func(c *Customer, fin bool) *Invoice {
		inv := &Invoice{CustomerID: c.ID, CustName: c.Name, CustStreet: c.Street, CustZip: c.Zip, CustCity: c.City, CustCountry: "DE", IssueDate: "2026-03-01", Items: []Item{{Description: "L", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900}}}
		if err := st.CreateDraft(inv); err != nil {
			t.Fatal(err)
		}
		if !fin {
			return inv
		}
		f, err := st.Finalize(inv.ID, fakeRender)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	a1, aDraft, b1 := mk(a, true), mk(a, false), mk(b, true)
	d, err := st.CreateDunning(a1.ID, 1, "2026-03-25", fakeDunning)
	if err != nil {
		t.Fatal(err)
	}
	q := &Quote{}
	q.CustomerID, q.CustName, q.CustStreet, q.CustZip, q.CustCity, q.CustCountry = a.ID, a.Name, a.Street, a.Zip, a.City, "DE"
	q.IssueDate, q.Items = "2026-03-01", []Item{beratung}
	if err := st.SaveQuoteDraft(q); err != nil {
		t.Fatal(err)
	}
	qDraft := &Quote{}
	qDraft.CustomerID, qDraft.IssueDate, qDraft.Items = a.ID, "2026-03-01", []Item{beratung}
	st.SaveQuoteDraft(qDraft)
	if _, err := st.IssueQuote(q.ID, fakeQuotePDF); err != nil {
		t.Fatal(err)
	}

	// nur festgeschriebene Rechnungen und ausgestellte Angebote; Ziel muss existieren
	if _, err := st.CreatePortalLink(PortalInvoice, aDraft.ID, "", "h0", "admin"); !isValidation(err) {
		t.Errorf("Entwurf: %v", err)
	}
	if _, err := st.CreatePortalLink(PortalQuote, qDraft.ID, "", "h0", "admin"); !isValidation(err) {
		t.Errorf("Angebotsentwurf: %v", err)
	}
	if _, err := st.CreatePortalLink(PortalCustomer, 999, "", "h0", "admin"); err != ErrNotFound {
		t.Errorf("unbekannter Kunde: %v", err)
	}
	if _, err := st.CreatePortalLink("alles", a.ID, "", "h0", "admin"); !isValidation(err) {
		t.Errorf("unbekannte Art: %v", err)
	}
	yesterday := time.Now().In(Loc).AddDate(0, 0, -1).Format("2006-01-02")
	for _, exp := range []string{yesterday, "2026-02-30", "morgen"} {
		if _, err := st.CreatePortalLink(PortalCustomer, a.ID, exp, "h0", "admin"); !isValidation(err) {
			t.Errorf("Ablauf %s: %v", exp, err)
		}
	}

	cl, err := st.CreatePortalLink(PortalCustomer, a.ID, Today(), "hc", "admin") // gilt heute noch
	if err != nil {
		t.Fatal(err)
	}
	if cl.Label != "Kunde A" || cl.CustomerID != a.ID || cl.CreatedBy != "admin" || cl.KindLabel() != "alle Dokumente" {
		t.Errorf("Link: %+v", cl)
	}
	got, err := st.PortalLinkByHash("hc")
	if err != nil || got.ID != cl.ID {
		t.Fatalf("Abruf: %v", err)
	}
	docs, err := st.PortalDocuments(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs.Invoices) != 1 || docs.Invoices[0].ID != a1.ID {
		t.Errorf("Rechnungen: %+v", docs.Invoices)
	}
	if len(docs.Quotes) != 1 || docs.Quotes[0].ID != q.ID {
		t.Errorf("Angebote: %+v", docs.Quotes)
	}
	if len(docs.Dunnings) != 1 || docs.Dunnings[0].ID != d.ID || docs.Dunnings[0].InvoiceNumber != a1.Number {
		t.Errorf("Mahnungen: %+v", docs.Dunnings)
	}

	// Dokument-Link: genau dieses Dokument; Mahnung mit gemahnter Rechnung
	il, _ := st.CreatePortalLink(PortalInvoice, b1.ID, "", "hi", "admin")
	if il.CustomerID != b.ID || il.Label != b1.Number || il.CustName != "Kunde B" {
		t.Errorf("Rechnungslink: %+v", il)
	}
	docs, _ = st.PortalDocuments(il)
	if len(docs.Invoices) != 1 || docs.Invoices[0].ID != b1.ID || len(docs.Quotes)+len(docs.Dunnings) != 0 {
		t.Errorf("Rechnungslink-Dokumente: %+v", docs)
	}
	dl, _ := st.CreatePortalLink(PortalDunning, d.ID, "", "hd", "admin")
	docs, _ = st.PortalDocuments(dl)
	if len(docs.Dunnings) != 1 || len(docs.Invoices) != 1 || docs.Invoices[0].ID != a1.ID || dl.CustomerID != a.ID {
		t.Errorf("Mahnungslink: %+v", docs)
	}

	// Listen je Ziel und je Kunde
	if ls, _ := st.PortalLinks(PortalLinkFilter{Kind: PortalInvoice, TargetID: b1.ID, ActiveOnly: true}); len(ls) != 1 || ls[0].ID != il.ID {
		t.Errorf("Liste Rechnung: %+v", ls)
	}
	if ls, _ := st.PortalLinks(PortalLinkFilter{CustomerID: a.ID}); len(ls) != 2 {
		t.Errorf("Liste Kunde A: %d", len(ls))
	}

	// Widerruf: danach unbrauchbar; zweiter Widerruf → nicht gefunden
	if _, err := st.RevokePortalLink(il.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PortalLinkByHash("hi"); err != ErrNotFound {
		t.Errorf("widerrufen: %v", err)
	}
	if _, err := st.RevokePortalLink(il.ID); err != ErrNotFound {
		t.Errorf("doppelt widerrufen: %v", err)
	}
	// abgelaufen (gestern) → ungültig
	st.db.Exec("UPDATE portal_links SET expires_on = ? WHERE id = ?", yesterday, cl.ID)
	if _, err := st.PortalLinkByHash("hc"); err != ErrNotFound {
		t.Errorf("abgelaufen: %v", err)
	}
	if ls, _ := st.PortalLinks(PortalLinkFilter{ActiveOnly: true}); len(ls) != 1 || ls[0].ID != dl.ID {
		t.Errorf("aktive: %+v", ls)
	}
	if n, err := st.RevokeAllPortalLinks(); err != nil || n != 2 { // Mahnungslink und der abgelaufene
		t.Errorf("alle widerrufen: %d %v", n, err)
	}
	if err := st.TouchPortalLink(dl.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.PortalLink(dl.ID); l.Uses != 1 || l.LastUsedAt == "" {
		t.Errorf("Abrufzähler: %+v", l)
	}
	// Datenbank erzwingt genau ein Ziel passend zur Art
	if _, err := st.db.Exec("INSERT INTO portal_links(token_hash, kind, customer_id, invoice_id, created_at) VALUES('x','invoice',?,?, '')", a.ID, a1.ID); err == nil {
		t.Error("CHECK fehlt")
	}
	if _, err := st.CreatePortalLink(PortalCustomer, a.ID, "", "hc", "admin"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("doppelter Hash: %v", err)
	}
}
