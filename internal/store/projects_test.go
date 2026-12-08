package store

import (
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
