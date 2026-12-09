package store

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHoursAndValues(t *testing.T) {
	for m, want := range map[int64]int64{0: 0, 1: 17, 2: 33, 3: 50, 20: 333, 50: 833, 60: 1000, 75: 1250, 90: 1500, 1440: 24000} {
		if got := HoursMilli(m); got != want {
			t.Errorf("HoursMilli(%d) = %d, want %d", m, got, want)
		}
	}
	for _, c := range []struct{ m, rate, want int64 }{
		{90, 8500, 12750}, // 1,5 h × 85,00
		{50, 8000, 6667},  // 66,666… → 66,67
		{1, 100, 2},       // 1,666… → 2
		{1, 90, 2},        // 1,5 → 2 (halbe Cent aufrunden)
		{1, 89, 1},        // 1,483… → 1
		{0, 8500, 0}, {60, 0, 0},
	} {
		if got := MinutesValue(c.m, c.rate); got != c.want {
			t.Errorf("MinutesValue(%d, %d) = %d, want %d", c.m, c.rate, got, c.want)
		}
	}
	for _, c := range []struct {
		m    int64
		inc  int
		want int64
	}{{7, 15, 15}, {15, 15, 15}, {16, 15, 30}, {0, 15, 0}, {7, 1, 7}, {61, 60, 120}, {1, 6, 6}, {59, 30, 60}} {
		if got := RoundUpMinutes(c.m, c.inc); got != c.want {
			t.Errorf("RoundUpMinutes(%d, %d) = %d", c.m, c.inc, got)
		}
	}
	if FormatMinutes(0) != "0:00" || FormatMinutes(65) != "1:05" || FormatMinutes(1530) != "25:30" {
		t.Error("FormatMinutes")
	}
}

func TestParseDuration(t *testing.T) {
	ok := map[string]int64{"1:30": 90, "0:05": 5, "24:00": 1440, "1,5": 90, "1.5": 90, "1,25": 75, "0,1": 6, "2": 120, "2h": 120,
		"1,5 Std.": 90, "90m": 90, "90 min": 90, "45 Minuten": 45, " 3 ": 180, ",5": 30, "0,0167": 0}
	delete(ok, "0,0167") // keine vollen Minuten, siehe unten
	for in, want := range ok {
		if got, err := ParseDuration(in); err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "1:5", "1:60", "-1", "1,0167", "0,333", "25", "1e2", "1:30:00", "2000 min", "+1", "1,12345"} {
		if _, err := ParseDuration(in); err == nil {
			t.Errorf("ParseDuration(%q) angenommen", in)
		}
	}
}

func TestElapsedMinutes(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]int64{0: 1, time.Second: 1, 59 * time.Second: 1, time.Minute: 1, 61 * time.Second: 2,
		90 * time.Minute: 90, -time.Minute: 1} {
		if got := ElapsedMinutes(t0, t0.Add(d)); got != want {
			t.Errorf("ElapsedMinutes(%v) = %d, want %d", d, got, want)
		}
	}
}

// ISO-Kalenderwochen über den Jahreswechsel und in Jahren mit 53 Wochen.
func TestISOWeeks(t *testing.T) {
	for _, c := range []struct {
		year, week int
		monday     string
	}{
		{2026, 1, "2025-12-29"}, {2026, 50, "2026-12-07"}, {2026, 53, "2026-12-28"}, {2027, 1, "2027-01-04"},
		{2024, 1, "2024-01-01"}, {2021, 1, "2021-01-04"}, {2020, 53, "2020-12-28"}, {2025, 52, "2025-12-22"},
	} {
		if got := ISOWeekStart(c.year, c.week).Format("2006-01-02"); got != c.monday {
			t.Errorf("KW %d/%d beginnt %s, want %s", c.week, c.year, got, c.monday)
		}
	}
	for y, n := range map[int]int{2020: 53, 2021: 52, 2024: 52, 2025: 52, 2026: 53, 2027: 52} {
		if got := WeeksInYear(y); got != n {
			t.Errorf("WeeksInYear(%d) = %d, want %d", y, got, n)
		}
	}
}

func projectFixture(t *testing.T, st *Store, rate int64, inc int) (*Project, *Customer) {
	t.Helper()
	c := &Customer{Name: "Kunde GmbH", Street: "Weg 1", Zip: "54321", City: "Köln", Country: "DE"}
	if err := st.CreateCustomer(c); err != nil {
		t.Fatal(err)
	}
	p := &Project{Name: "Website-Relaunch", CustomerID: c.ID, Status: "active", HourlyRateCents: rate, IncrementMinutes: inc}
	if err := st.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func entry(t *testing.T, st *Store, p *Project, task int64, date string, minutes int64, note string, billable bool) *TimeEntry {
	t.Helper()
	e := &TimeEntry{ProjectID: p.ID, TaskID: task, Date: date, Minutes: minutes, Note: note, Billable: billable}
	if err := st.SaveTimeEntry(e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestProjectValidation(t *testing.T) {
	st := openTest(t)
	for name, p := range map[string]*Project{
		"Projektnamen":       {Name: " ", Status: "active", IncrementMinutes: 1},
		"unbekannter Status": {Name: "X", Status: "offen", IncrementMinutes: 1},
		"Abrechnungstakt":    {Name: "X", Status: "active", IncrementMinutes: 7},
		"Kunde nicht":        {Name: "X", Status: "active", IncrementMinutes: 1, CustomerID: 99},
		"Stundensatz":        {Name: "X", Status: "active", IncrementMinutes: 1, HourlyRateCents: -1},
		"Stundenbudget":      {Name: "X", Status: "active", IncrementMinutes: 1, BudgetMinutes: 60*100000 + 1},
	} {
		if err := st.SaveProject(p); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	p, _ := projectFixture(t, st, 8500, 1)
	task, err := st.AddTask(p.ID, "Konzept")
	if err != nil {
		t.Fatal(err)
	}
	other := &Project{Name: "Anderes", Status: "active", IncrementMinutes: 1}
	st.SaveProject(other)
	for name, e := range map[string]*TimeEntry{
		"gültiges Datum":         {ProjectID: p.ID, Date: "2026-02-30", Minutes: 10},
		"Bitte eine Dauer":       {ProjectID: p.ID, Date: "2026-12-01"},
		"höchstens 24 Stunden":   {ProjectID: p.ID, Date: "2026-12-01", Minutes: 1441},
		"Bitte ein Projekt":      {ProjectID: 999, Date: "2026-12-01", Minutes: 10},
		"gehört nicht zu diesem": {ProjectID: other.ID, TaskID: task.ID, Date: "2026-12-01", Minutes: 10},
		"Kommentar ist zu lang":  {ProjectID: p.ID, Date: "2026-12-01", Minutes: 10, Note: strings.Repeat("x", 501)},
	} {
		if err := st.SaveTimeEntry(e); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Schaltjahr: 29.02.2028 gültig
	entry(t, st, p, task.ID, "2028-02-29", 1440, "", true)
	if err := st.DeleteTask(task.ID); err == nil {
		t.Error("Aufgabe mit Zeiten gelöscht")
	}
	if err := st.DeleteProject(p.ID); err == nil || !strings.Contains(err.Error(), "abgeschlossen") {
		t.Errorf("Projekt mit Zeiten gelöscht: %v", err)
	}
	if err := st.DeleteProject(other.ID); err != nil {
		t.Errorf("leeres Projekt: %v", err)
	}
	tasks, _ := st.Tasks(p.ID)
	if len(tasks) != 1 || tasks[0].Minutes != 1440 {
		t.Errorf("Aufgaben: %+v", tasks)
	}
	st.SetTaskDone(task.ID, true)
	t2, _ := st.AddTask(p.ID, "Umsetzung")
	if tasks, _ = st.Tasks(p.ID); tasks[0].ID != t2.ID || !tasks[1].Done() {
		t.Errorf("offene Aufgaben zuerst: %+v", tasks)
	}
}

func TestTimer(t *testing.T) {
	st := openTest(t)
	p, _ := projectFixture(t, st, 8500, 1)
	t0 := time.Date(2026, 12, 7, 22, 59, 30, 0, time.UTC) // 23:59:30 in Berlin
	run, stopped, err := st.StartTimer(p.ID, 0, "Telefonat", true, t0)
	if err != nil || stopped != nil || !run.Running() || run.Date != "2026-12-07" {
		t.Fatalf("Start: %+v %v", run, err)
	}
	if r, _ := st.RunningTimer(); r == nil || r.ID != run.ID {
		t.Fatal("laufende Stoppuhr nicht gefunden")
	}
	// zweite Stoppuhr: erste wird beendet (über Mitternacht, Datum bleibt der Starttag)
	run2, stopped, err := st.StartTimer(p.ID, 0, "", false, t0.Add(42*time.Minute+10*time.Second))
	if err != nil || stopped == nil || stopped.ID != run.ID || stopped.Minutes != 43 || stopped.Date != "2026-12-07" {
		t.Fatalf("Wechsel: %+v %v", stopped, err)
	}
	if run2.Date != "2026-12-08" || run2.Billable {
		t.Errorf("zweite Stoppuhr: %+v", run2)
	}
	// Datenbank erlaubt keine zweite laufende Stoppuhr
	if _, err := st.db.Exec(`INSERT INTO time_entries(project_id, entry_date, minutes, started_at, created_at, updated_at)
		VALUES(?, '2026-12-08', 0, '2026-12-08T10:00:00Z', 'x', 'x')`, p.ID); err == nil {
		t.Error("zwei laufende Stoppuhren")
	}
	// laufende Stoppuhren zählen nicht und sind nicht abrechenbar
	if pp, _ := st.Project(p.ID); pp.Minutes != 43 {
		t.Errorf("Projektzeit: %d", pp.Minutes)
	}
	if _, err := st.BillTimes(p.ID, []int64{run2.ID}, BillTotal, 8500, 1900, &Invoice{CustName: "K"}); err == nil {
		t.Error("laufende Stoppuhr abgerechnet")
	}
	// länger als 24 Stunden: bleibt stehen
	if _, err := st.StopTimer(t0.Add(25 * time.Hour)); err == nil || !strings.Contains(err.Error(), "24 Stunden") {
		t.Errorf("über 24 h: %v", err)
	}
	if r, _ := st.RunningTimer(); r == nil {
		t.Fatal("Stoppuhr nach Fehler weg")
	}
	// von Hand eintragen beendet sie
	r, _ := st.RunningTimer()
	r.Minutes = 120
	if err := st.SaveTimeEntry(r); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.RunningTimer(); r != nil {
		t.Error("Stoppuhr läuft nach Eintragen weiter")
	}
	if s, err := st.StopTimer(t0); s != nil || err != nil {
		t.Errorf("Stopp ohne Stoppuhr: %+v %v", s, err)
	}
}

// Abrechnen: Takt 15 min, 85,00 €/h, 19 %.
// Einträge 50 / 20 / 70 min → je Eintrag gerundet 60 / 30 / 75 min = 1,000 / 0,500 / 1,250 h
// = 85,00 + 42,50 + 106,25 = 233,75 € netto; USt 19 % = 44,4125 → 44,41; brutto 278,16.
func TestBillTimes(t *testing.T) {
	st := invoiceStore(t, false)
	p, c := projectFixture(t, st, 8500, 15)
	konzept, _ := st.AddTask(p.ID, "Konzept")
	e1 := entry(t, st, p, konzept.ID, "2026-12-01", 50, "Workshop", true)
	e2 := entry(t, st, p, konzept.ID, "2026-12-02", 20, "", true)
	e3 := entry(t, st, p, 0, "2026-12-03", 70, "Abstimmung", true)
	free := entry(t, st, p, 0, "2026-12-03", 30, "Kulanz", false)
	ids := []int64{e3.ID, e1.ID, e2.ID}

	base := func() *Invoice {
		inv := &Invoice{IssueDate: "2026-12-05"}
		inv.ApplyCustomer(c)
		return inv
	}
	if _, err := st.BillTimes(p.ID, []int64{free.ID}, BillTotal, 8500, 1900, base()); err == nil || !strings.Contains(err.Error(), "nicht abrechenbar") {
		t.Errorf("nicht abrechenbar: %v", err)
	}
	for _, c := range []struct {
		group string
		items []Item
	}{
		{BillPerEntry, []Item{
			{Description: "01.12.2026 · Konzept: Workshop", QtyMilli: 1000},
			{Description: "02.12.2026 · Konzept", QtyMilli: 500},
			{Description: "03.12.2026: Abstimmung", QtyMilli: 1250}}},
		{BillPerTask, []Item{
			{Description: "Website-Relaunch – Konzept (01.12.2026 – 02.12.2026)", QtyMilli: 1500},
			{Description: "Website-Relaunch – Weitere Leistungen (03.12.2026)", QtyMilli: 1250}}},
		{BillTotal, []Item{{Description: "Website-Relaunch – Leistungen 01.12.2026 – 03.12.2026", QtyMilli: 2750}}},
	} {
		inv, err := st.BillTimes(p.ID, ids, c.group, 8500, 1900, base())
		if err != nil {
			t.Fatalf("%s: %v", c.group, err)
		}
		if inv.NetCents != 23375 || inv.TaxCents != 4441 || inv.GrossCents != 27816 {
			t.Errorf("%s: %d/%d/%d", c.group, inv.NetCents, inv.TaxCents, inv.GrossCents)
		}
		if len(inv.Items) != len(c.items) {
			t.Fatalf("%s: %d Positionen", c.group, len(inv.Items))
		}
		for k, want := range c.items {
			got := inv.Items[k]
			if got.Description != want.Description || got.QtyMilli != want.QtyMilli || got.Unit != "Std." || got.PriceCents != 8500 || got.RateBP != 1900 {
				t.Errorf("%s Position %d: %+v", c.group, k, got)
			}
		}
		if inv.ServiceFrom != "2026-12-01" || inv.ServiceTo != "2026-12-03" || st.DocProject("invoice", inv.ID) != p.ID {
			t.Errorf("%s: Zeitraum %s–%s, Projekt %d", c.group, inv.ServiceFrom, inv.ServiceTo, st.DocProject("invoice", inv.ID))
		}
		// zweites Abrechnen derselben Einträge scheitert, Einträge gesperrt
		if _, err := st.BillTimes(p.ID, ids, BillTotal, 8500, 1900, base()); err == nil || !strings.Contains(err.Error(), "schon abgerechnet") {
			t.Errorf("doppelt abgerechnet: %v", err)
		}
		locked, _ := st.TimeEntry(e1.ID)
		locked.Minutes = 1
		if err := st.SaveTimeEntry(locked); err == nil {
			t.Error("abgerechneter Eintrag geändert")
		}
		if err := st.DeleteTimeEntry(e1.ID); err == nil {
			t.Error("abgerechneter Eintrag gelöscht")
		}
		// Entwurf löschen: wieder abrechenbar
		if err := st.DeleteDraft(inv.ID); err != nil {
			t.Fatal(err)
		}
		if un, _ := st.TimeEntries(TimeFilter{ProjectID: p.ID, Unbilled: true}); len(un) != 4 {
			t.Fatalf("nach Löschen: %d offen", len(un))
		}
	}

	// ohne Takt: 50 min = 0,833 h × 80,00 = 66,64 (Positionsbetrag aus der gedruckten Menge)
	p2, _ := projectFixture(t, st, 8000, 1)
	e := entry(t, st, p2, 0, "2026-12-04", 50, "", true)
	inv, err := st.BillTimes(p2.ID, []int64{e.ID}, BillPerEntry, 8000, 1900, base())
	if err != nil || inv.Items[0].QtyMilli != 833 || inv.NetCents != 6664 || inv.ServiceTo != "" {
		t.Errorf("ohne Takt: %v %+v", err, inv)
	}

	// festschreiben und stornieren: Zeiten wieder abrechenbar, Storno im Projekt
	inv, err = st.BillTimes(p.ID, ids, BillTotal, 8500, 1900, base())
	if err != nil {
		t.Fatal(err)
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if billed, _ := st.TimeEntries(TimeFilter{InvoiceID: fin.ID}); len(billed) != 3 || billed[0].InvoiceNumber != fin.Number {
		t.Errorf("abgerechnet: %+v", billed)
	}
	sto, err := st.Cancel(fin.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if st.DocProject("invoice", sto.ID) != p.ID {
		t.Error("Storno nicht im Projekt")
	}
	if un, _ := st.TimeEntries(TimeFilter{ProjectID: p.ID, Unbilled: true}); len(un) != 4 {
		t.Errorf("nach Storno: %d offen", len(un))
	}
	if err := st.DeleteDraft(fin.ID); err == nil {
		t.Error("festgeschriebene Rechnung gelöscht")
	}
}

// Gleichzeitiges Abrechnen derselben Einträge: genau ein Entwurf entsteht.
func TestBillTimesConcurrent(t *testing.T) {
	st := invoiceStore(t, false)
	p, c := projectFixture(t, st, 6000, 1)
	e := entry(t, st, p, 0, "2026-12-01", 60, "", true)
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			inv := &Invoice{}
			inv.ApplyCustomer(c)
			if _, err := st.BillTimes(p.ID, []int64{e.ID}, BillTotal, 6000, 1900, inv); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if okCount != 1 {
		t.Errorf("%d Entwürfe für denselben Eintrag", okCount)
	}
	invs, _ := st.Invoices(InvoiceFilter{ProjectID: p.ID, Limit: -1})
	if len(invs) != 1 {
		t.Errorf("%d Rechnungen im Projekt", len(invs))
	}
}

// Finanzübersicht: Rechnung 233,75 netto (bezahlt 100,00), Beleg 100,00 netto / 119,00 brutto, Angebot 500,00,
// offene Zeit 50 min → Takt 15 = 60 min × 85,00 = 85,00. Budget 1.000,00 € und 10 h.
func TestProjectFinance(t *testing.T) {
	st := invoiceStore(t, false)
	p, c := projectFixture(t, st, 8500, 15)
	p.BudgetCents, p.BudgetMinutes = 100000, 600
	st.SaveProject(p)
	e1 := entry(t, st, p, 0, "2026-12-01", 165, "", true)
	entry(t, st, p, 0, "2026-12-02", 50, "", true)
	entry(t, st, p, 0, "2026-12-02", 40, "", false)
	inv := &Invoice{IssueDate: "2026-12-05"}
	inv.ApplyCustomer(c)
	inv, err := st.BillTimes(p.ID, []int64{e1.ID}, BillTotal, 8500, 1900, inv) // 165 min → 2,750 h = 233,75
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := st.ProjectFinance(p.ID); f.RevenueCents != 0 {
		t.Errorf("Entwurf zählt als Umsatz: %d", f.RevenueCents)
	}
	fin, _ := st.Finalize(inv.ID, fakeRender)
	st.AddPayment(fin.ID, "2026-12-10", 10000, 0, "manual", "")
	r := &Receipt{Kind: "expense", Date: "2026-12-03", Supplier: "Fotograf", Category: "fremdleistungen", GrossCents: 11900, TaxCents: 1900, NetCents: 10000}
	if err := st.SaveReceipt(r); err != nil {
		t.Fatal(err)
	}
	st.SetDocProject("receipt", r.ID, p.ID)
	q := &Quote{}
	q.ApplyCustomer(c)
	q.IssueDate, q.Items = "2026-11-20", []Item{{Description: "Pflege", QtyMilli: 1000, PriceCents: 50000, RateBP: 1900}}
	st.SaveQuoteDraft(q)
	st.IssueQuote(q.ID, fakeQuotePDF)
	st.SetDocProject("quote", q.ID, p.ID)

	f, err := st.ProjectFinance(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := ProjectFinance{RevenueCents: 23375, PaidCents: 10000, OpenCents: 27816 - 10000, CostCents: 10000, QuotesCents: 50000,
		UnbilledMinutes: 60, UnbilledCents: 8500, ResultCents: 13375, BudgetUsedCents: 31875, BudgetPercent: 31, HoursPercent: 42}
	if *f != want {
		t.Errorf("Finanzen:\n got %+v\nwant %+v", *f, want)
	}
	// Kleinunternehmer: Kosten brutto
	set, _ := st.Settings()
	set.SmallBusiness = true
	st.SaveSettings(set)
	if f, _ := st.ProjectFinance(p.ID); f.CostCents != 11900 {
		t.Errorf("Kleinunternehmer-Kosten: %d", f.CostCents)
	}
	// Wechsel zur Regelbesteuerung am 02.12.2026 nachgetragen: Beleg vom 03.12. wieder netto; ein zweiter Beleg vom
	// 01.12. (noch Kleinunternehmer) brutto → 100,00 + 59,50
	st.db.Exec("DELETE FROM small_business_changes")
	if err := st.AddSmallBusinessChange("2026-12-02", false); err != nil {
		t.Fatal(err)
	}
	r2 := &Receipt{Kind: "expense", Date: "2026-12-01", Supplier: "Druckerei", Category: "fremdleistungen", GrossCents: 5950, TaxCents: 950, NetCents: 5000}
	if err := st.SaveReceipt(r2); err != nil {
		t.Fatal(err)
	}
	st.SetDocProject("receipt", r2.ID, p.ID)
	if f, _ := st.ProjectFinance(p.ID); f.CostCents != 15950 {
		t.Errorf("Kosten über den Wechsel: %d", f.CostCents)
	}
	st.SetDocProject("receipt", r2.ID, 0)
	// Zuordnung lösen
	st.SetDocProject("receipt", r.ID, 0)
	if f, _ := st.ProjectFinance(p.ID); f.CostCents != 0 {
		t.Error("Zuordnung nicht gelöst")
	}
	if err := st.SetDocProject("receipt", r.ID, 999); err == nil {
		t.Error("unbekanntes Projekt")
	}
	if err := st.SetDocProject("mahnung", r.ID, p.ID); err == nil {
		t.Error("unbekannte Dokumentart")
	}
	// Rechnung aus Angebot übernimmt das Projekt
	st.SetQuoteStatus(q.ID, "accepted")
	fromQ, err := st.QuoteToInvoice(q.ID)
	if err != nil || st.DocProject("invoice", fromQ.ID) != p.ID {
		t.Errorf("Rechnung aus Angebot: %v", err)
	}
}

func TestWeekReport(t *testing.T) {
	st := openTest(t)
	a, _ := projectFixture(t, st, 0, 1)
	b := &Project{Name: "Archiv", Status: "active", IncrementMinutes: 1}
	st.SaveProject(b)
	// KW 1/2026: Mo 29.12.2025 bis So 04.01.2026 (über den Jahreswechsel)
	entry(t, st, a, 0, "2025-12-28", 60, "Sonntag davor", true) // KW 52/2025
	entry(t, st, a, 0, "2025-12-29", 90, "", true)
	entry(t, st, a, 0, "2025-12-31", 30, "", false)
	entry(t, st, b, 0, "2026-01-01", 45, "", true)
	entry(t, st, a, 0, "2026-01-04", 15, "", true)
	entry(t, st, a, 0, "2026-01-05", 60, "KW 2", true)
	r, err := st.Week(2026, 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Days[0] != "2025-12-29" || r.Days[6] != "2026-01-04" {
		t.Fatalf("Tage: %v", r.Days)
	}
	if r.Total != 180 || r.Billable != 150 || r.DayTotals != [7]int64{90, 0, 30, 45, 0, 0, 15} || len(r.Entries) != 4 {
		t.Errorf("Summen: %d/%d %v %d", r.Total, r.Billable, r.DayTotals, len(r.Entries))
	}
	if len(r.Rows) != 2 || r.Rows[0].ProjectName != "Archiv" || r.Rows[0].Total != 45 || r.Rows[1].Days != [7]int64{90, 0, 30, 0, 0, 0, 15} {
		t.Errorf("Zeilen: %+v", r.Rows)
	}
	if _, err := st.Week(2025, 53); err == nil {
		t.Error("KW 53/2025 gibt es nicht")
	}
	if r, err := st.Week(2026, 53); err != nil || r.Days[0] != "2026-12-28" || r.Days[6] != "2027-01-03" {
		t.Errorf("KW 53/2026: %v", err)
	}
}

func TestRebillCents(t *testing.T) {
	r := &Receipt{NetCents: 10000, TaxCents: 1900, GrossCents: 11900}
	for _, c := range []struct {
		small  bool
		markup int64
		want   int64
	}{
		{false, 0, 10000}, {false, 1000, 11000}, {true, 0, 11900}, {true, 1000, 13090}, {false, 10000, 20000},
	} {
		if got := RebillCents(r, c.small, c.markup); got != c.want {
			t.Errorf("RebillCents(small=%v, %d) = %d, want %d", c.small, c.markup, got, c.want)
		}
	}
	// 33,33 × 12,5 % = 4,16625 → 4,17 (kaufmännisch); 33,33 × 1,5 % = 0,49995 → 0,50
	odd := &Receipt{NetCents: 3333, GrossCents: 3966}
	if got := RebillCents(odd, false, 1250); got != 3750 {
		t.Errorf("12,5 %%: %d", got)
	}
	if got := RebillCents(odd, false, 150); got != 3383 {
		t.Errorf("1,5 %%: %d", got)
	}
}

func projectExpense(t *testing.T, st *Store, p *Project, supplier, date string, net, tax int64) *Receipt {
	t.Helper()
	r := &Receipt{Kind: "expense", Date: date, Supplier: supplier, Description: "Material", Category: "sonstige", NetCents: net, TaxCents: tax, GrossCents: net + tax}
	if err := st.SaveReceipt(r); err != nil {
		t.Fatal(err)
	}
	if p != nil {
		if err := st.SetDocProject("receipt", r.ID, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// Zeiten und Belege zusammen: 90 min × 80,00 = 120,00; Beleg 50,00 netto + 10 % = 55,00; zusammen 175,00 netto,
// 19 % = 33,25, brutto 208,25.
func TestBillReceipts(t *testing.T) {
	st := invoiceStore(t, false)
	p, c := projectFixture(t, st, 8000, 1)
	e := entry(t, st, p, 0, "2026-12-02", 90, "Montage", true)
	r := projectExpense(t, st, p, "Baumarkt", "2026-12-01", 5000, 950)
	other := projectExpense(t, st, nil, "Tankstelle", "2026-12-01", 4000, 760)
	income := &Receipt{Kind: "income", Date: "2026-12-01", Supplier: "Zahler", Category: "einnahme_sonstige", NetCents: 100, GrossCents: 100}
	st.SaveReceipt(income)
	base := func() *Invoice {
		inv := &Invoice{}
		inv.ApplyCustomer(c)
		return inv
	}
	if list, _ := st.RebillableReceipts(p.ID); len(list) != 1 || list[0].ID != r.ID {
		t.Fatalf("weiterberechenbar: %+v", list)
	}
	for name, req := range map[string]BillRequest{
		"gehört nicht zu diesem Projekt": {ProjectID: p.ID, ReceiptIDs: []int64{other.ID}, RateBP: 1900},
		"Nur Ausgabenbelege":             {ProjectID: 0, ReceiptIDs: []int64{income.ID}, RateBP: 1900},
		"Aufschlag":                      {ProjectID: p.ID, ReceiptIDs: []int64{r.ID}, MarkupBP: 10001},
		"mindestens einen":               {ProjectID: p.ID},
		"nur mit Projekt":                {TimeIDs: []int64{e.ID}, RateCents: 8000, Group: BillTotal},
	} {
		if _, err := st.Bill(req, base()); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	inv, err := st.Bill(BillRequest{ProjectID: p.ID, TimeIDs: []int64{e.ID}, ReceiptIDs: []int64{r.ID}, Group: BillTotal,
		RateCents: 8000, RateBP: 1900, MarkupBP: 1000}, base())
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Items) != 2 || inv.NetCents != 17500 || inv.TaxCents != 3325 || inv.GrossCents != 20825 {
		t.Fatalf("Rechnung: %d/%d/%d %+v", inv.NetCents, inv.TaxCents, inv.GrossCents, inv.Items)
	}
	if it := inv.Items[1]; it.Description != "Auslage 01.12.2026: Baumarkt – Material" || it.PriceCents != 5500 || it.QtyMilli != 1000 || it.RateBP != 1900 {
		t.Errorf("Belegposition: %+v", it)
	}
	if inv.ServiceFrom != "2026-12-02" || inv.ServiceTo != "" {
		t.Errorf("Zeitraum aus den Zeiten: %s–%s", inv.ServiceFrom, inv.ServiceTo)
	}
	if got, _ := st.Receipt(r.ID); got.RebillInvoiceID != inv.ID {
		t.Error("Beleg nicht verknüpft")
	}
	if _, err := st.Bill(BillRequest{ProjectID: p.ID, ReceiptIDs: []int64{r.ID}, RateBP: 1900}, base()); err == nil || !strings.Contains(err.Error(), "schon weiterberechnet (Entwurf)") {
		t.Errorf("doppelt: %v", err)
	}
	// Entwurf löschen gibt Beleg frei
	st.DeleteDraft(inv.ID)
	if list, _ := st.RebillableReceipts(p.ID); len(list) != 1 {
		t.Error("Beleg nach Löschen nicht frei")
	}
	// ohne Projekt, nur Beleg: kein Leistungszeitraum, keine Projektzuordnung
	inv, err = st.Bill(BillRequest{ReceiptIDs: []int64{other.ID}, RateBP: 1900}, base())
	if err != nil || inv.NetCents != 4000 || inv.ServiceFrom != "" || st.DocProject("invoice", inv.ID) != 0 {
		t.Errorf("ohne Projekt: %v %+v", err, inv)
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Receipt(other.ID); got.RebillNumber != fin.Number {
		t.Errorf("Rechnungsnummer am Beleg: %q", got.RebillNumber)
	}
	if _, err := st.Cancel(fin.ID, fakeRender); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Receipt(other.ID); got.RebillInvoiceID != 0 {
		t.Error("Beleg nach Storno nicht frei")
	}
}

// Kleinunternehmer: Kosten brutto weiterberechnen (keine Vorsteuer), keine USt auf der Rechnung.
func TestBillReceiptsSmallBusiness(t *testing.T) {
	st := invoiceStore(t, true)
	p, c := projectFixture(t, st, 0, 1)
	r := projectExpense(t, st, p, "Druckerei", "2026-12-01", 10000, 1900)
	inv := &Invoice{SmallBusiness: true}
	inv.ApplyCustomer(c)
	inv, err := st.Bill(BillRequest{ProjectID: p.ID, ReceiptIDs: []int64{r.ID}, RateBP: 1900, MarkupBP: 500}, inv)
	if err != nil {
		t.Fatal(err)
	}
	// 119,00 + 5 % = 124,95
	if inv.NetCents != 12495 || inv.TaxCents != 0 || inv.GrossCents != 12495 {
		t.Errorf("Kleinunternehmer: %d/%d/%d", inv.NetCents, inv.TaxCents, inv.GrossCents)
	}
}

// Stundennachweis: beim Festschreiben einmal erzeugt, unveränderlich, bleibt nach Storno erhalten.
func TestTimesheetStored(t *testing.T) {
	st := invoiceStore(t, false)
	var calls int
	var got *Timesheet
	st.SetTimesheetRenderer(func(ts *Timesheet, seller Settings, draft bool) ([]byte, error) {
		calls++
		got = ts
		return []byte("%PDF Nachweis " + ts.Invoice.Number), nil
	})
	p, c := projectFixture(t, st, 6000, 15)
	t1, _ := st.AddTask(p.ID, "Pflege")
	entry(t, st, p, t1.ID, "2026-12-03", 10, "Update", true)
	entry(t, st, p, 0, "2026-12-01", 50, "Analyse", true)
	ids := []int64{}
	all, _ := st.TimeEntries(TimeFilter{ProjectID: p.ID})
	for _, e := range all {
		ids = append(ids, e.ID)
	}
	inv := &Invoice{}
	inv.ApplyCustomer(c)
	inv, err := st.BillTimes(p.ID, ids, BillPerEntry, 6000, 1900, inv)
	if err != nil {
		t.Fatal(err)
	}
	if !st.HasTimesheet(inv.ID) {
		t.Error("Entwurf: Vorschau möglich")
	}
	if ts, _ := st.Timesheet(inv.ID); ts == nil || ts.Minutes != 60 || ts.BilledMinutes != 75 || ts.Entries[0].Date != "2026-12-01" || ts.IncrementMinutes != 15 {
		t.Errorf("Vorschau: %+v", ts)
	}
	if _, err := st.TimesheetPDF(inv.ID); err != ErrNotFound {
		t.Error("Entwurf hat gespeicherten Nachweis")
	}
	fin, err := st.Finalize(inv.ID, fakeRender)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := st.TimesheetPDF(fin.ID)
	if err != nil || string(pdf) != "%PDF Nachweis "+fin.Number || calls != 1 || got.Invoice.Number != fin.Number || got.ProjectName != "Website-Relaunch" {
		t.Fatalf("gespeichert: %q %v calls=%d", pdf, err, calls)
	}
	if _, err := st.db.Exec("UPDATE invoice_timesheets SET pdf = x'00'"); err == nil {
		t.Error("Nachweis änderbar")
	}
	if _, err := st.db.Exec("DELETE FROM invoice_timesheets"); err == nil {
		t.Error("Nachweis löschbar")
	}
	if _, err := st.Cancel(fin.ID, fakeRender); err != nil {
		t.Fatal(err)
	}
	if pdf2, _ := st.TimesheetPDF(fin.ID); string(pdf2) != string(pdf) || calls != 1 {
		t.Error("Nachweis nach Storno verändert")
	}
	// Rechnung ohne Zeiten: kein Nachweis
	plain := &Invoice{}
	plain.ApplyCustomer(c)
	plain.Items = []Item{{Description: "X", QtyMilli: 1000, PriceCents: 100, RateBP: 1900}}
	st.CreateDraft(plain)
	f2, _ := st.Finalize(plain.ID, fakeRender)
	if st.HasTimesheet(f2.ID) || calls != 1 {
		t.Error("Nachweis ohne Zeiten")
	}
	// Fehler beim Erzeugen: Festschreiben scheitert, nichts vergeben
	st.SetTimesheetRenderer(func(*Timesheet, Settings, bool) ([]byte, error) { return nil, errors.New("kaputt") })
	all, _ = st.TimeEntries(TimeFilter{ProjectID: p.ID, Unbilled: true})
	inv = &Invoice{}
	inv.ApplyCustomer(c)
	inv, _ = st.BillTimes(p.ID, []int64{all[0].ID}, BillTotal, 6000, 1900, inv)
	if _, err := st.Finalize(inv.ID, fakeRender); err == nil || !strings.Contains(err.Error(), "Stundennachweis") {
		t.Errorf("Fehler: %v", err)
	}
	if again, _ := st.Invoice(inv.ID); !again.IsDraft() || again.Number != "" {
		t.Error("trotz Fehler festgeschrieben")
	}
}

func TestTimeExternalRef(t *testing.T) {
	st := openTest(t)
	p, _ := projectFixture(t, st, 0, 1)
	e := &TimeEntry{ProjectID: p.ID, Date: "2026-12-01", Minutes: 30, Billable: true, ExternalRef: "tick-1"}
	if err := st.SaveTimeEntry(e); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveTimeEntry(&TimeEntry{ProjectID: p.ID, Date: "2026-12-01", Minutes: 30, ExternalRef: " tick-1 "}); err != ErrDuplicateRef {
		t.Errorf("doppelt: %v", err)
	}
	if got, err := st.TimeEntryByExternalRef("tick-1"); err != nil || got.ID != e.ID {
		t.Errorf("finden: %v", err)
	}
	// ohne Ref beliebig viele
	entry(t, st, p, 0, "2026-12-01", 5, "", true)
	entry(t, st, p, 0, "2026-12-01", 5, "", true)
}

func TestSearchProjects(t *testing.T) {
	st := openTest(t)
	p, _ := projectFixture(t, st, 0, 1)
	st.AddTask(p.ID, "Logo_Entwurf 100%")
	done := &Project{Name: "Altprojekt Kunde GmbH", Status: "done", IncrementMinutes: 1}
	st.SaveProject(done)
	for q, want := range map[string]int{"relaunch": 1, "Kunde GmbH": 2, "logo_entw": 1, "100%": 1, "o_E": 1, "x_y": 0, "Altprojekt": 1} {
		r, err := st.Search(q)
		if err != nil || len(r.Projects) != want {
			t.Errorf("Suche %q: %d Projekte (%v)", q, len(r.Projects), err)
		}
	}
}

// Monats- und Jahresbericht: Monatsgrenzen, Schaltjahr, Jahreswechsel, abgerechnet/offen.
func TestTimeReport(t *testing.T) {
	st := invoiceStore(t, false)
	a, c := projectFixture(t, st, 6000, 1)
	b := &Project{Name: "Archiv", Status: "active", IncrementMinutes: 1}
	st.SaveProject(b)
	entry(t, st, a, 0, "2027-12-31", 30, "Vorjahr", true)
	e1 := entry(t, st, a, 0, "2028-01-31", 60, "", true)
	entry(t, st, a, 0, "2028-02-01", 45, "", true)
	entry(t, st, a, 0, "2028-02-29", 15, "Schalttag", false)
	entry(t, st, b, 0, "2028-02-29", 120, "", true)
	entry(t, st, a, 0, "2028-12-31", 10, "", true)
	entry(t, st, a, 0, "2029-01-01", 999, "Folgejahr", true)
	inv := &Invoice{}
	inv.ApplyCustomer(c)
	if _, err := st.BillTimes(a.ID, []int64{e1.ID}, BillTotal, 6000, 1900, inv); err != nil {
		t.Fatal(err)
	}
	y, err := st.TimeReport(2028, 0)
	if err != nil {
		t.Fatal(err)
	}
	if y.From != "2028-01-01" || y.To != "2028-12-31" || y.Sum.Minutes != 250 || y.Sum.Billable != 235 || y.Sum.Billed != 60 || y.Sum.Unbilled != 175 {
		t.Errorf("Jahr: %+v", y.Sum)
	}
	if y.Sum.Months != [12]int64{60, 180, 0, 0, 0, 0, 0, 0, 0, 0, 0, 10} {
		t.Errorf("Monate: %v", y.Sum.Months)
	}
	if len(y.Rows) != 2 || y.Rows[0].ProjectName != "Archiv" || y.Rows[1].Months[1] != 60 || y.Rows[1].Minutes != 130 {
		t.Errorf("Zeilen: %+v", y.Rows)
	}
	feb, _ := st.TimeReport(2028, 2)
	if feb.From != "2028-02-01" || feb.To != "2028-02-29" || feb.Sum.Minutes != 180 || feb.Sum.Billable != 165 {
		t.Errorf("Februar 2028: %s–%s %+v", feb.From, feb.To, feb.Sum)
	}
	if feb27, _ := st.TimeReport(2027, 2); feb27.To != "2027-02-28" {
		t.Errorf("Februar 2027 endet %s", feb27.To)
	}
	if dec, _ := st.TimeReport(2027, 12); dec.Sum.Minutes != 30 || dec.To != "2027-12-31" {
		t.Errorf("Dezember 2027: %+v", dec.Sum)
	}
	if empty, _ := st.TimeReport(2020, 5); len(empty.Rows) != 0 || empty.Sum.Minutes != 0 {
		t.Error("leer")
	}
	for _, c := range [][2]int{{2028, 13}, {1999, 0}, {2028, -1}} {
		if _, err := st.TimeReport(c[0], c[1]); err == nil {
			t.Errorf("%v angenommen", c)
		}
	}
}
