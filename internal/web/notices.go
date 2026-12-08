package web

import (
	"fmt"
	"log/slog"
	"strings"
	"time"

	"billbird/internal/money"
	"billbird/internal/store"
)

// Notice ist ein Hinweis in der Übersicht. Hinweise werden bei jedem Aufruf aus dem
// aktuellen Stand berechnet und verschwinden, sobald die Ursache behoben ist.
type Notice struct {
	Level string // error (dringend) | warn (bitte erledigen) | info (zur Kenntnis)
	Text  string
	Href  string // Ziel des Links ("" = kein Link)
	Link  string // Linktext
}

// Urgent: zählt für die Markierung im Menü.
func (n Notice) Urgent() bool { return n.Level != "info" }

// notices sammelt alle Hinweise, dringende zuerst. Ein Fehler beim Lesen einer Quelle
// verhindert die übrigen Hinweise nicht.
func (s *Server) notices(now time.Time) []Notice {
	var errs, warns, infos []Notice
	add := func(n Notice) {
		switch n.Level {
		case "error":
			errs = append(errs, n)
		case "warn":
			warns = append(warns, n)
		default:
			infos = append(infos, n)
		}
	}
	logErr := func(src string, err error) { slog.Warn("hinweise", "quelle", src, "err", err) }
	today := now.In(store.Loc).Format("2006-01-02")
	year := now.In(store.Loc).Format("2006")

	settings, serr := s.st.Settings()
	if serr != nil {
		logErr("einstellungen", serr)
	} else if m := settings.Missing(); len(m) > 0 {
		add(Notice{"error", "Für gültige Rechnungen fehlen noch Angaben: " + strings.Join(m, ", ") + ".", "/settings", "Einstellungen"})
	}

	if conns, err := s.st.BankConnections(); err != nil {
		logErr("bank", err)
	} else {
		for _, c := range conns {
			switch {
			case c.Status == "removed" || c.Status == "pending":
			case c.Status == "expired" || c.Expired():
				add(Notice{"error", "Die Bankfreigabe für " + c.IBAN + " ist abgelaufen – es kommen keine neuen Umsätze mehr.", "/bank", "Neu verbinden"})
			case c.ExpiresSoon():
				add(Notice{"warn", "Die Bankfreigabe für " + c.IBAN + " läuft bald ab.", "/bank", "Neu verbinden"})
			case c.LastError != "":
				add(Notice{"error", "Kontoabruf " + c.IBAN + ": " + c.LastError, "/bank", "Bank"})
			}
		}
	}

	if pend, err := s.st.PendingSends(); err != nil {
		logErr("versand", err)
	} else {
		for _, p := range pend {
			add(Notice{"warn", fmt.Sprintf("Rechnung %s an %s wurde nicht automatisch versendet: %s.", p.Number, p.CustName, p.Problem),
				fmt.Sprintf("/invoices/%d", p.InvoiceID), "Rechnung öffnen"})
		}
	}

	if miss, err := s.st.MissingRulePayments(today); err != nil {
		logErr("daueraufträge", err)
	} else {
		for _, m := range miss {
			add(Notice{"warn", fmt.Sprintf("Erwartete Zahlung von %s (Regel „%s“) ist ausgeblieben: letzte am %s, erwartet am %s.",
				m.CustomerName, m.RuleName, germanDate(m.LastDate), germanDate(m.Expected)), fmt.Sprintf("/rules/%d", m.RuleID), "Regel"})
		}
	}

	if list, err := s.st.RecurringList(); err != nil {
		logErr("vorlagen", err)
	} else {
		for _, rc := range list {
			if rc.Active && rc.LastError != "" {
				add(Notice{"error", "Wiederkehrende Rechnung „" + rc.Name + "“: " + rc.LastError, fmt.Sprintf("/recurring/%d", rc.ID), "Vorlage"})
			}
		}
	}

	if s.cfg.Stripe != nil {
		if st, err := s.st.StripeState(); err != nil {
			logErr("stripe", err)
		} else if st.LastError != "" {
			add(Notice{"error", "Stripe-Abruf: " + st.LastError, "/stripe", "Stripe"})
		}
		if manual, err := s.st.StripeTxs("manual", 0); err != nil {
			logErr("stripe", err)
		} else if len(manual) > 0 {
			add(Notice{"warn", fmt.Sprintf("%d Stripe-Bewegung(en) auf der Prüfliste.", len(manual)), "/stripe", "Prüfen"})
		}
	}

	if serr == nil && settings.SmallBusiness {
		if ku, err := s.st.SmallBusinessStatus(now.In(store.Loc)); err != nil {
			logErr("kleinunternehmer", err)
		} else {
			switch ku.Status {
			case "hard":
				add(Notice{"error", "Umsatz über " + money.EUR(ku.HardLimit) + ": Die Kleinunternehmerregelung gilt ab diesem Umsatz nicht mehr (Hinweis, keine Steuerberatung).", "/reports", "Auswertung"})
			case "over":
				add(Notice{"warn", "Die Kleinunternehmer-Grenze von " + money.EUR(ku.Limit) + " ist überschritten – voraussichtlich gilt die Regelung im kommenden Jahr nicht mehr (Hinweis, keine Steuerberatung).", "/reports", "Auswertung"})
			case "warn":
				add(Notice{"warn", "Nach der Hochrechnung wird die Kleinunternehmer-Grenze von " + money.EUR(ku.Limit) + " in diesem Jahr knapp erreicht (Hinweis, keine Steuerberatung).", "/reports", "Auswertung"})
			}
		}
	}

	if over, err := s.st.Overdue(today); err != nil {
		logErr("überfällig", err)
	} else if len(over) > 0 {
		// Mahnvorschläge: je Rechnung, deren nächster Schritt fällig ist und deren Wartezeit verstrichen ist
		const maxSuggest = 10
		var rest, restSum int64
		shown := 0
		var sum int64
		for _, o := range over {
			sum += o.OpenCents()
			if !o.Suggest {
				continue
			}
			if shown == maxSuggest {
				rest++
				restSum += o.OpenCents()
				continue
			}
			shown++
			add(Notice{"warn", fmt.Sprintf("%s vorgeschlagen: Rechnung %s an %s, %s offen, %d Tage überfällig.",
				o.NextName(), o.Number, o.CustName, money.EUR(o.OpenCents()), o.DaysOverdue), "/dunning", "Mahnwesen"})
		}
		if rest > 0 {
			add(Notice{"warn", fmt.Sprintf("Weitere %d Mahnvorschläge über zusammen %s.", rest, money.EUR(restSum)), "/dunning", "Mahnwesen"})
		}
		add(Notice{"info", fmt.Sprintf("%d Rechnung(en) überfällig, zusammen %s offen.", len(over), money.EUR(sum)), "/dunning", "Mahnwesen"})
	}

	if st, err := s.st.Stats(year); err != nil {
		logErr("statistik", err)
	} else {
		if st.UnmatchedTx > 0 {
			add(Notice{"info", fmt.Sprintf("%d Bankbuchung(en) noch nicht zugeordnet.", st.UnmatchedTx), "/bank", "Zuordnen"})
		}
		if st.DraftCount > 0 {
			add(Notice{"info", fmt.Sprintf("%d Rechnungsentwurf/-entwürfe noch nicht festgeschrieben.", st.DraftCount), "/invoices?status=draft", "Entwürfe"})
		}
	}
	if nofile, err := s.st.Receipts(store.ReceiptFilter{Kind: "expense", Year: year, Status: "nofile", Limit: -1}); err != nil {
		logErr("belege", err)
	} else if len(nofile) > 0 {
		add(Notice{"info", fmt.Sprintf("%d Ausgabe(n) in diesem Jahr ohne Belegdatei – für das Finanzamt bitte nachreichen.", len(nofile)), "/receipts?status=nofile", "Belege"})
	}
	return append(append(errs, warns...), infos...)
}

// urgentNotices zählt die dringenden Hinweise (für die Markierung im Menü).
func urgentNotices(list []Notice) int {
	n := 0
	for _, x := range list {
		if x.Urgent() {
			n++
		}
	}
	return n
}
