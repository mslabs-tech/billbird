package store

import "testing"

func TestTermsFor(t *testing.T) {
	s := Settings{PaymentDays: 14, SkontoBP: 200, SkontoDays: 7}
	for name, c := range map[string]struct {
		cust *Customer
		want Terms
	}{
		"ohne Kunde":     {nil, Terms{14, 200, 7}},
		"Vorgabe":        {&Customer{}, Terms{14, 200, 7}},
		"eigenes Ziel":   {&Customer{OwnPaymentDays: true, PaymentDays: 30}, Terms{30, 200, 7}},
		"sofort fällig":  {&Customer{OwnPaymentDays: true, PaymentDays: 0, SkontoMode: "none"}, Terms{0, 0, 0}},
		"kein Skonto":    {&Customer{SkontoMode: "none"}, Terms{14, 0, 0}},
		"eigenes Skonto": {&Customer{SkontoMode: "own", SkontoBP: 300, SkontoDays: 10}, Terms{14, 300, 10}},
	} {
		if got := TermsFor(c.cust, s); got != c.want {
			t.Errorf("%s: %+v, erwartet %+v", name, got, c.want)
		}
	}
}

func TestCustomerTerms(t *testing.T) {
	st := invoiceStore(t, false)
	set, _ := st.Settings()
	set.SkontoBP, set.SkontoDays = 200, 7 // Zahlungsziel 14 Tage
	st.SaveSettings(set)

	c := &Customer{Name: "Langsam GmbH", Street: "Weg 1", Zip: "54321", City: "Köln", OwnPaymentDays: true, PaymentDays: 30,
		SkontoMode: "own", SkontoBP: 300, SkontoDays: 10}
	if err := st.CreateCustomer(c); err != nil {
		t.Fatal(err)
	}
	got, _ := st.Customer(c.ID)
	if !got.OwnPaymentDays || got.PaymentDays != 30 || got.SkontoMode != "own" || got.SkontoBP != 300 || got.SkontoDays != 10 {
		t.Fatalf("gespeichert: %+v", got)
	}
	// Modi wechseln: kein Skonto (0 in der DB), dann Vorgabe (NULL)
	got.SkontoMode, got.OwnPaymentDays = "none", false
	if err := st.UpdateCustomer(got); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.Customer(c.ID); got.SkontoMode != "none" || got.OwnPaymentDays {
		t.Errorf("kein Skonto: %+v", got)
	}
	got.SkontoMode = ""
	st.UpdateCustomer(got)
	if got, _ = st.Customer(c.ID); got.SkontoMode != "" || TermsFor(got, set) != (Terms{14, 200, 7}) {
		t.Errorf("Vorgabe: %+v", got)
	}
	// ungültig
	for name, bad := range map[string]Customer{
		"eigenes ohne Prozent":           {Name: "x", SkontoMode: "own", SkontoDays: 7},
		"eigenes ohne Frist":             {Name: "x", SkontoMode: "own", SkontoBP: 200},
		"Skonto 100 %":                   {Name: "x", SkontoMode: "own", SkontoBP: 10000, SkontoDays: 7},
		"Ziel kürzer als Vorgabe-Skonto": {Name: "x", OwnPaymentDays: true, PaymentDays: 5},
		"eigenes Skonto > Ziel":          {Name: "x", SkontoMode: "own", SkontoBP: 200, SkontoDays: 20},
		"Ziel negativ":                   {Name: "x", OwnPaymentDays: true, PaymentDays: -1, SkontoMode: "none"},
		"Modus unbekannt":                {Name: "x", SkontoMode: "viel"},
	} {
		b := bad
		if err := st.CreateCustomer(&b); !isValidation(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// sofort fällig ohne Skonto ist erlaubt
	if err := st.CreateCustomer(&Customer{Name: "Bar", OwnPaymentDays: true, PaymentDays: 0, SkontoMode: "none"}); err != nil {
		t.Errorf("sofort fällig: %v", err)
	}

	// Festschreiben: Fälligkeit aus dem Zahlungsziel des Kunden (30 Tage über den Jahreswechsel)
	got.OwnPaymentDays, got.PaymentDays, got.SkontoMode, got.SkontoBP, got.SkontoDays = true, 30, "own", 300, 10
	if err := st.UpdateCustomer(got); err != nil {
		t.Fatal(err)
	}
	inv := &Invoice{CustomerID: c.ID, IssueDate: "2026-12-07", Items: []Item{{Description: "x", QtyMilli: 1000, PriceCents: 10000, RateBP: 1900}}}
	inv.ApplyCustomer(got)
	inv.ApplyTerms(TermsFor(got, set))
	st.CreateDraft(inv)
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if fin.DueDate != "2027-01-06" || fin.SkontoBP != 300 || fin.SkontoDate() != "2026-12-17" {
		t.Errorf("Festschreiben: %s %d %s", fin.DueDate, fin.SkontoBP, fin.SkontoDate())
	}
	// eingetragene Fälligkeit hat Vorrang
	inv2 := &Invoice{CustomerID: c.ID, CustName: "x", IssueDate: "2026-12-07", DueDate: "2026-12-20",
		Items: []Item{{Description: "x", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}}}
	st.CreateDraft(inv2)
	if fin, _ := st.Finalize(inv2.ID, fakeRender); fin.DueDate != "2026-12-20" {
		t.Errorf("eigene Fälligkeit: %s", fin.DueDate)
	}

	// Angebot → Rechnung übernimmt die Bedingungen des Kunden
	q := &Quote{ValidUntil: "2026-12-31"}
	q.CustomerID, q.CustName, q.IssueDate = c.ID, "Langsam GmbH", "2026-12-07"
	q.Items = []Item{{Description: "x", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}}
	st.SaveQuoteDraft(q)
	st.IssueQuote(q.ID, fakeQuotePDF)
	qi, err := st.QuoteToInvoice(q.ID)
	if err != nil || qi.SkontoBP != 300 || qi.SkontoDays != 10 {
		t.Errorf("aus Angebot: %v %d %d", err, qi.SkontoBP, qi.SkontoDays)
	}
}
