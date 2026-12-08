package web

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"billbird/internal/store"
	"billbird/internal/tax"
)

// taxYear liest das Jahr der Steuerschätzung: ab 2000 bis zum laufenden Jahr, sonst das laufende.
func taxYear(v string, now time.Time) int {
	if y, err := strconv.Atoi(v); err == nil && y >= 2000 && y <= now.Year() {
		return y
	}
	return now.Year()
}

// taxPage zeigt die Schätzung von Einkommensteuer, Soli und Kirchensteuer auf den Gewinn
// (EÜR nach Zahlungsdatum) und die empfohlene Rücklage – als Orientierung, nicht als Beratung.
func (s *Server) taxPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	return s.renderTax(w, r, rs, nil, "")
}

func (s *Server) renderTax(w http.ResponseWriter, r *http.Request, rs *reqState, form *store.TaxProfile, errMsg string) error {
	now := time.Now().In(store.Loc)
	year := taxYear(r.FormValue("jahr"), now)
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	e, err := s.st.EUR(strconv.Itoa(year), settings.SmallBusiness)
	if err != nil {
		return err
	}
	p, err := s.st.TaxProfile(year)
	if err != nil {
		return err
	}
	if form != nil { // ungültige Eingabe: Formular mit den eingegebenen Werten zeigen
		p = *form
	}
	days := time.Date(year, 12, 31, 0, 0, 0, 0, store.Loc).YearDay()
	day := days
	if year == now.Year() {
		day = now.YearDay()
	}
	res := tax.Estimate(tax.Input{Year: year, ProfitCents: e.Profit, Day: day, Days: days,
		OtherIncome: p.OtherIncome, Deductions: p.Deductions, Joint: p.Joint, ChurchBP: p.ChurchBP, Prepaid: p.Prepaid})
	return s.render(w, rs, "tax", Page{Title: fmt.Sprintf("Steuerschätzung %d", year), Nav: "reports", Error: errMsg, Data: map[string]any{
		"Year": strconv.Itoa(year), "Years": yearOptions(), "E": e, "P": p, "R": res, "Current": year == now.Year(),
		"Stichtag": now.Format("2006-01-02"), "SmallBusiness": settings.SmallBusiness, "OtherTariff": res.TariffYear != year,
	}})
}

func (s *Server) taxSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	now := time.Now().In(store.Loc)
	p := store.TaxProfile{Year: taxYear(r.FormValue("jahr"), now), Joint: r.FormValue("joint") == "1"}
	switch r.FormValue("church") {
	case "8":
		p.ChurchBP = 800
	case "9":
		p.ChurchBP = 900
	}
	var e1, e2, e3 error
	p.OtherIncome, e1 = formMoney(r, "other")
	p.Deductions, e2 = formMoney(r, "deductions")
	p.Prepaid, e3 = formMoney(r, "prepaid")
	for _, err := range []error{e1, e2, e3} {
		if err != nil {
			return s.renderTax(w, r, rs, &p, err.Error())
		}
	}
	if err := s.st.SaveTaxProfile(p); err != nil {
		return s.renderTax(w, r, rs, &p, err.Error())
	}
	s.st.Audit(rs.user.Username, "angaben steuerschätzung gespeichert", "", 0, strconv.Itoa(p.Year))
	return s.redirect(w, r, rs, fmt.Sprintf("/reports/steuer?jahr=%d", p.Year), "Angaben gespeichert.")
}
