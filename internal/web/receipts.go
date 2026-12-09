package web

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"billbird/internal/einvoice"
	"billbird/internal/money"
	"billbird/internal/store"
)

const maxReceiptFile = 15 << 20

func (s *Server) receiptList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	q := r.URL.Query()
	f := store.ReceiptFilter{Kind: q.Get("kind"), Year: q.Get("jahr"), Status: q.Get("status"), Category: q.Get("kat"), Q: q.Get("q")}
	if f.Kind == "" {
		f.Kind = "expense"
	}
	if f.Year == "" && q.Get("jahr") == "" && !q.Has("jahr") {
		f.Year = time.Now().In(store.Loc).Format("2006")
	}
	list, err := s.st.Receipts(f)
	if err != nil {
		return err
	}
	var net, tax, gross int64
	for _, rc := range list {
		net, tax, gross = net+rc.NetCents, tax+rc.TaxCents, gross+rc.GrossCents
	}
	return s.render(w, rs, "receipts", Page{Title: "Belege", Nav: "receipts", Data: map[string]any{
		"List": list, "F": f, "Net": net, "Tax": tax, "Gross": gross, "Years": yearOptions(),
	}})
}

func yearOptions() []string {
	y := time.Now().In(store.Loc).Year()
	var out []string
	for i := 0; i < 6; i++ {
		out = append(out, fmt.Sprint(y-i))
	}
	return out
}

func (s *Server) receiptExport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	list, err := s.st.Receipts(store.ReceiptFilter{Year: r.URL.Query().Get("jahr"), Limit: -1})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="belege.csv"`)
	w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cats, err := s.st.CategoryMap()
	if err != nil {
		return err
	}
	cw.Write([]string{"Belegnr.", "Art", "Datum", "Lieferant/Zahler", "Rechnungsnr.", "Beschreibung", "Kategorie", "Netto", "Steuer", "Brutto", "Bezahlt am", "Zahlart", "Dateien"})
	for _, rc := range list {
		kind := "Ausgabe"
		if rc.Kind == "income" {
			kind = "Einnahme"
		}
		cw.Write([]string{rc.Number, kind, rc.Date, rc.Supplier, rc.ExternalNo, rc.Description, catName(cats, rc.Category),
			money.Format(rc.NetCents, 2), money.Format(rc.TaxCents, 2), money.Format(rc.GrossCents, 2), rc.PaidAt, rc.PaymentMethod, fmt.Sprint(rc.FileCount)})
	}
	cw.Flush()
	return cw.Error()
}

func (s *Server) renderReceipt(w http.ResponseWriter, rs *reqState, rc *store.Receipt, tx *store.BankTx, errMsg string) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	data := map[string]any{"R": rc, "Tx": tx, "Settings": settings, "Rate": "", "Today": store.Today(),
		"Project": s.formProject(rs, "receipt", rc.ID)}
	if rc.ID > 0 && rc.Kind == "expense" && rc.RebillInvoiceID == 0 {
		if custs, err := s.st.Customers(false, ""); err == nil {
			data["Customers"] = custs
		}
	}
	if rc.Kind == "expense" {
		names, err := s.st.SupplierNames()
		if err != nil {
			return err
		}
		data["SupplierNames"] = names
	}
	if rc.ID > 0 {
		txs, err := s.st.FindTransactions(store.TxFilter{ReceiptID: rc.ID})
		if err != nil {
			return err
		}
		data["Txs"] = txs
		// Eingehende E-Rechnung lesbar anzeigen (Pflicht: menschenlesbare Darstellung)
		e, name := s.receiptEInvoice(rc)
		if e != nil {
			data["EInvoice"], data["EInvoiceFile"] = e, name
		}
		tr, hint := s.receiptTransfer(rc, e)
		data["Transfer"], data["TransferHint"] = tr, hint
	}
	if c, ok := s.st.Category(rc.Category); ok && c.Asset {
		data["IsAsset"] = true
		if rc.ID > 0 {
			a := store.NewAsset(*rc, s.smallBusinessOn(rc.AcquisitionDate(), settings))
			data["Asset"] = &a
		}
	}
	if rc.GrossCents != 0 && rc.NetCents != 0 && rc.TaxCents != 0 {
		data["Rate"] = money.Input(money.RoundDiv(rc.TaxCents*10000, rc.NetCents), 2)
	}
	title := "Neuer Beleg"
	if rc.ID > 0 {
		title = "Beleg " + rc.Number
	}
	return s.render(w, rs, "receipt", Page{Title: title, Nav: "receipts", Error: errMsg, Data: data})
}

func (s *Server) receiptNew(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	rc := &store.Receipt{Kind: "expense", Date: store.Today(), Category: "sonstige"}
	takeProject(r, rs, "projekt")
	if r.URL.Query().Get("kind") == "income" {
		rc.Kind, rc.Category = "income", "einnahme_sonstige"
	} else if id := formInt(r, "supplier"); id > 0 {
		if x, err := s.st.Supplier(id); err == nil {
			rc.Supplier, rc.SupplierVatID = x.Name, x.VatID
			if c := s.st.SupplierCategory(x.Name, "expense"); c != "" {
				rc.Category = c
			}
		}
	}
	var tx *store.BankTx
	if id := formInt(r, "tx"); id > 0 {
		var err error
		if tx, err = s.st.Transaction(id); err != nil {
			return err
		}
		rc.Date, rc.Supplier, rc.Description = tx.BookingDate, tx.Counterparty, tx.Purpose
		rc.PaidAt, rc.PaymentMethod = tx.BookingDate, "bank"
		rc.GrossCents = -tx.AmountCents
		if tx.AmountCents > 0 {
			rc.Kind, rc.Category, rc.GrossCents = "income", "einnahme_sonstige", tx.AmountCents
		}
		if l, err := s.st.Learner(); err == nil {
			if sg := l.Suggest(tx); sg.Action == "receipt" {
				rc.Category, rc.Supplier = sg.Category, sg.Supplier
				if sg.Description != "" {
					rc.Description = sg.Description
				}
			}
		}
		if c := s.st.SupplierCategory(rc.Supplier, rc.Kind); c != "" && (rc.Category == "sonstige" || rc.Category == "einnahme_sonstige") {
			rc.Category = c
		}
		rc.NetCents = rc.GrossCents
	}
	return s.renderReceipt(w, rs, rc, tx, "")
}

func (s *Server) receiptShow(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	rc, err := s.st.Receipt(id)
	if err != nil {
		return err
	}
	return s.renderReceipt(w, rs, rc, nil, "")
}

// smallBusinessOn liefert den Kleinunternehmer-Status an einem Tag (Zeiträume aus den Einstellungen); bei einem
// Lesefehler den heutigen.
func (s *Server) smallBusinessOn(date string, settings store.Settings) bool {
	v, err := s.st.SmallBusinessAt(date)
	if err != nil {
		return settings.SmallBusiness
	}
	return v
}

// amountsFromForm: Brutto ist Pflicht; Steuer entweder direkt oder über den Steuersatz.
func (s *Server) amountsFromForm(r *http.Request, rc *store.Receipt, smallBusiness bool) error {
	gross, err := money.Parse(r.FormValue("gross"), 2)
	if err != nil {
		return errors.New("Bruttobetrag fehlt oder ist ungültig")
	}
	cat, _ := s.st.Category(rc.Category)
	rc.GrossCents = gross
	if cat.NoInputTax {
		rc.NetCents, rc.TaxCents = gross, 0
		return nil
	}
	if t := strings.TrimSpace(r.FormValue("tax")); t != "" {
		tax, err := money.Parse(t, 2)
		if err != nil {
			return errors.New("Steuerbetrag ungültig")
		}
		rc.TaxCents, rc.NetCents = tax, gross-tax
		return nil
	}
	rate := int64(0)
	if v := strings.TrimSpace(r.FormValue("rate")); v != "" {
		if rate, err = money.Parse(v, 2); err != nil || rate < 0 || rate > 10000 {
			return errors.New("Steuersatz ungültig")
		}
	}
	net, _ := money.NetFromGross(gross, rate)
	rc.NetCents, rc.TaxCents = net, gross-net
	return nil
}

func (s *Server) receiptSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	takeProject(r, rs, "project")
	rc := &store.Receipt{Kind: "expense"}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if rc, err = s.st.Receipt(id); err != nil {
			return err
		}
	} else if r.FormValue("kind") == "income" {
		rc.Kind = "income"
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	rc.Date, rc.DueDate, rc.PaidAt = formDate(r, "date"), formDate(r, "due_date"), formDate(r, "paid_at")
	rc.Supplier, rc.SupplierVatID, rc.ExternalNo = f("supplier"), strings.ReplaceAll(f("supplier_vat_id"), " ", ""), f("external_no")
	rc.Description, rc.Category, rc.Notes = f("description"), f("category"), r.FormValue("notes")
	if rc.Source == "learned" { // vom Nutzer geprüft bzw. korrigiert
		rc.Source = "manual"
	}
	// 10-Tage-Regel: Auswahl gilt nur, solange das Zahlungsdatum im Fenster liegt
	rc.EURYear = f("eur_year")
	if _, ok := store.TenDayWindow(rc.PaidAt); !ok {
		rc.EURYear = ""
	}
	rc.AssetMethod, rc.AcquiredOn, rc.DisposedOn = f("asset_method"), formDate(r, "acquired_on"), formDate(r, "disposed_on")
	rc.AssetLifeYears = 0
	if v := f("asset_life_years"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			n = -1 // wird beim Speichern als ungültig gemeldet
		}
		rc.AssetLifeYears = n
	}
	rc.PaymentMethod = f("payment_method")
	switch rc.PaymentMethod {
	case "bank", "cash", "private", "":
	default:
		rc.PaymentMethod = ""
	}
	if rc.PaidAt != "" && rc.PaymentMethod == "" {
		rc.PaymentMethod = "bank"
	}
	if rc.PaidAt == "" {
		rc.PaymentMethod = ""
	}
	var tx *store.BankTx
	if id := formInt(r, "tx"); id > 0 && rc.ID == 0 {
		if tx, err = s.st.Transaction(id); err != nil {
			return err
		}
		if rc.PaidAt == "" {
			rc.PaidAt, rc.PaymentMethod = tx.BookingDate, "bank"
		}
		rc.Source, rc.SupplierIBAN = "bank", tx.IBAN
	}
	if err := s.amountsFromForm(r, rc, settings.SmallBusiness); err != nil {
		return s.renderReceipt(w, rs, rc, tx, err.Error())
	}
	isNew := rc.ID == 0
	if err := s.st.SaveReceipt(rc); err != nil {
		return s.renderReceipt(w, rs, rc, tx, err.Error())
	}
	if tx != nil {
		if err := s.st.LinkTransactionReceipt(tx.ID, rc.ID); err != nil {
			return err
		}
	}
	msg := "Beleg gespeichert."
	if rc.SupplierCreated {
		msg += fmt.Sprintf(" Neuer Lieferant „%s“ angelegt.", rc.Supplier)
	}
	if r.MultipartForm != nil {
		for _, fh := range r.MultipartForm.File["file"] {
			if err := s.attachFile(rc.ID, fh); err != nil {
				msg += " Datei " + fh.Filename + ": " + err.Error()
			}
		}
	}
	if err := s.saveDocProject(r, "receipt", rc.ID); err != nil {
		return err
	}
	action := "beleg geändert"
	if isNew {
		action = "beleg angelegt"
	}
	s.st.Audit(rs.user.Username, action, "receipt", rc.ID, rc.Number+" "+money.EUR(rc.GrossCents))
	if tx != nil {
		return s.redirect(w, r, rs, "/bank?status=new&dir=out", msg)
	}
	return s.redirect(w, r, rs, fmt.Sprintf("/receipts/%d", rc.ID), msg)
}

// readUpload prüft Typ und Größe einer hochgeladenen Belegdatei.
func readUpload(fh *multipart.FileHeader) (data []byte, mime string, err error) {
	if fh.Size > maxReceiptFile {
		return nil, "", errors.New("Datei ist größer als 15 MB")
	}
	f, err := fh.Open()
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, maxReceiptFile+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxReceiptFile {
		return nil, "", errors.New("Datei ist größer als 15 MB")
	}
	detected := http.DetectContentType(data)
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	switch {
	case strings.HasPrefix(detected, "application/pdf"):
		mime = "application/pdf"
	case detected == "image/png", detected == "image/jpeg", detected == "image/webp":
		mime = detected
	case strings.HasPrefix(detected, "text/xml") || ext == ".xml":
		if _, err := einvoice.ParseXML(data); err != nil {
			return nil, "", errors.New("XML-Datei ist keine lesbare E-Rechnung")
		}
		mime = "application/xml"
	default:
		return nil, "", errors.New("nur PDF, PNG, JPEG, WebP oder E-Rechnung (XML) erlaubt")
	}
	return data, mime, nil
}

func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if len(name) > 150 {
		name = name[len(name)-150:]
	}
	return safeFilename(name)
}

func (s *Server) attachFile(receiptID int64, fh *multipart.FileHeader) error {
	data, mime, err := readUpload(fh)
	if err != nil {
		return err
	}
	return s.st.AddReceiptFile(receiptID, cleanName(fh.Filename), mime, data)
}

// receiptUpload legt für jede hochgeladene Datei einen Beleg an. E-Rechnungen
// (XML oder ZUGFeRD-PDF) werden ausgelesen und füllen den Beleg vor.
func (s *Server) receiptUpload(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	if r.MultipartForm == nil || len(r.MultipartForm.File["file"]) == 0 {
		return s.redirect(w, r, rs, "/receipts", "Bitte mindestens eine Datei auswählen.")
	}
	var created []int64
	var msgs []string
	for _, fh := range r.MultipartForm.File["file"] {
		data, mime, err := readUpload(fh)
		if err != nil {
			msgs = append(msgs, fh.Filename+": "+err.Error())
			continue
		}
		sum := sha256.Sum256(data)
		if id, err := s.st.ReceiptByFileHash(hex.EncodeToString(sum[:])); err == nil {
			msgs = append(msgs, fmt.Sprintf("%s ist schon vorhanden (Beleg #%d)", fh.Filename, id))
			continue
		}
		rc := &store.Receipt{Kind: "expense", Date: store.Today(), Category: "sonstige", Source: "upload"}
		if e, _, err := einvoice.Parse(data); err == nil {
			s.fillFromEInvoice(rc, e)
		}
		if err := s.st.SaveReceipt(rc); err != nil {
			msgs = append(msgs, fh.Filename+": "+err.Error())
			continue
		}
		if err := s.st.AddReceiptFile(rc.ID, cleanName(fh.Filename), mime, data); err != nil {
			return err
		}
		s.st.Audit(rs.user.Username, "beleg hochgeladen", "receipt", rc.ID, fh.Filename)
		created = append(created, rc.ID)
	}
	msg := fmt.Sprintf("%d Beleg(e) angelegt.", len(created))
	if len(msgs) > 0 {
		msg += " " + strings.Join(msgs, " · ")
	}
	if len(created) == 1 {
		return s.redirect(w, r, rs, fmt.Sprintf("/receipts/%d", created[0]), msg+" Bitte Angaben prüfen.")
	}
	return s.redirect(w, r, rs, "/receipts?status=", msg+" Belege mit 0,00 € bitte vervollständigen.")
}

func (s *Server) fillFromEInvoice(rc *store.Receipt, e *einvoice.Invoice) {
	rc.Source = "einvoice"
	if e.IssueDate != "" {
		rc.Date = e.IssueDate
	}
	rc.Supplier, rc.SupplierVatID, rc.ExternalNo, rc.DueDate = e.SellerName, e.SellerVatID, e.Number, e.DueDate
	rc.SupplierIBAN = e.IBAN
	var names []string
	for _, l := range e.Lines {
		if l.Name != "" && len(names) < 3 {
			names = append(names, l.Name)
		}
	}
	rc.Description = strings.Join(names, ", ")
	if len(e.Lines) > 3 {
		rc.Description += fmt.Sprintf(" (+%d weitere)", len(e.Lines)-3)
	}
	sign := int64(1)
	if e.CreditNote {
		sign = -1
	}
	rc.NetCents, rc.TaxCents, rc.GrossCents = sign*e.NetCents, sign*e.TaxCents, sign*(e.NetCents+e.TaxCents)
	if c := s.st.SupplierCategory(rc.Supplier, "expense"); c != "" {
		if cat, ok := s.st.Category(c); ok && !cat.NoInputTax {
			rc.Category = c
		}
	}
	var notes []string
	if e.IBAN != "" {
		notes = append(notes, "IBAN: "+e.IBAN)
	}
	if e.PaymentRef != "" {
		notes = append(notes, "Verwendungszweck: "+e.PaymentRef)
	}
	if e.Currency != "EUR" {
		notes = append(notes, "Achtung: Währung "+e.Currency)
	}
	rc.Notes = strings.Join(notes, "\n")
}

func (s *Server) receiptDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	rc, err := s.st.Receipt(id)
	if err != nil {
		return err
	}
	if err := s.st.DeleteReceipt(id); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "beleg gelöscht", "receipt", id, fmt.Sprintf("%s %s %s", rc.Number, rc.Supplier, money.EUR(rc.GrossCents)))
	return s.redirect(w, r, rs, "/receipts", "Beleg "+rc.Number+" gelöscht.")
}

func (s *Server) receiptFileAdd(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.st.Receipt(id); err != nil {
		return err
	}
	back := fmt.Sprintf("/receipts/%d", id)
	if r.MultipartForm == nil || len(r.MultipartForm.File["file"]) == 0 {
		return s.redirect(w, r, rs, back, "Bitte eine Datei auswählen.")
	}
	var msgs []string
	for _, fh := range r.MultipartForm.File["file"] {
		if err := s.attachFile(id, fh); err != nil {
			msgs = append(msgs, fh.Filename+": "+err.Error())
		}
	}
	s.st.Audit(rs.user.Username, "datei hinzugefügt", "receipt", id, "")
	if len(msgs) > 0 {
		return s.redirect(w, r, rs, back, strings.Join(msgs, " · "))
	}
	return s.redirect(w, r, rs, back, "Datei hinzugefügt.")
}

func (s *Server) receiptFileGet(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	f, data, err := s.st.ReceiptFileData(id)
	if err != nil {
		return err
	}
	ctype, disp := f.Mime, "inline"
	if f.Mime == "application/xml" {
		ctype = "text/plain; charset=utf-8" // nie als XML/HTML interpretieren lassen
	}
	if r.URL.Query().Get("download") == "1" {
		disp, ctype = "attachment", f.Mime
	}
	// Nur geprüfte Typen (PDF, Bilder; XML als Text) – mit nosniff kann der
	// Browser daraus kein HTML/Skript machen.
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, safeFilename(f.Name)))
	_, err = w.Write(data)
	return err
}

func (s *Server) receiptFileDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	f, _, err := s.st.ReceiptFileData(id)
	if err != nil {
		return err
	}
	if err := s.st.DeleteReceiptFile(id); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "datei gelöscht", "receipt", f.ReceiptID, f.Name)
	return s.redirect(w, r, rs, fmt.Sprintf("/receipts/%d", f.ReceiptID), "Datei gelöscht.")
}

// ---------- Ausgaberegeln ----------

func (s *Server) expenseRuleForm(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	rule := &store.ExpenseRule{Active: true, RateBP: settings.DefaultTaxRateBP, Category: "sonstige", Description: "{zweck}"}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if rule, err = s.st.ExpenseRule(id); err != nil {
			return err
		}
	} else if txID := formInt(r, "tx"); txID > 0 {
		tx, err := s.st.Transaction(txID)
		if err != nil {
			return err
		}
		rule.Name, rule.Supplier = tx.Counterparty, tx.Counterparty
		rule.MatchCounterparty, rule.MatchIBAN = tx.Counterparty, tx.IBAN
		if l, err := s.st.Learner(); err == nil {
			if sg := l.Suggest(tx); sg.Action == "receipt" {
				rule.Category, rule.Supplier = sg.Category, sg.Supplier
			}
		}
	}
	return s.render(w, rs, "expense_rule", Page{Title: "Ausgaberegel", Nav: "rules", Data: map[string]any{"R": rule, "Settings": settings}})
}

func (s *Server) expenseRuleSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	rule := &store.ExpenseRule{}
	if r.PathValue("id") != "" {
		if rule.ID, err = pathID(r); err != nil {
			return err
		}
	}
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	rule.Name, rule.MatchCounterparty, rule.MatchPurpose = f("name"), f("match_counterparty"), f("match_purpose")
	rule.MatchIBAN = strings.ToUpper(strings.ReplaceAll(f("match_iban"), " ", ""))
	rule.Supplier, rule.Description, rule.Category = f("supplier"), f("description"), f("category")
	rule.Active = r.FormValue("active") == "1"
	var e1, e2, e3 error
	rule.MinCents, e1 = formMoney(r, "min")
	rule.MaxCents, e2 = formMoney(r, "max")
	rule.RateBP = settings.DefaultTaxRateBP
	if v := f("rate"); v != "" {
		rule.RateBP, e3 = money.Parse(v, 2)
	}
	errMsg := ""
	if err := errors.Join(e1, e2, e3); err != nil {
		errMsg = err.Error()
	} else if err := s.st.SaveExpenseRule(rule); err != nil {
		errMsg = err.Error()
	}
	if errMsg != "" {
		return s.render(w, rs, "expense_rule", Page{Title: "Ausgaberegel", Nav: "rules", Error: errMsg, Data: map[string]any{"R": rule, "Settings": settings}})
	}
	s.st.Audit(rs.user.Username, "ausgaberegel gespeichert", "expense_rule", rule.ID, rule.Name)
	res, err := s.processTransactions(r.Context(), rs.user.Username)
	if err != nil {
		return err
	}
	return s.redirect(w, r, rs, "/rules", "Ausgaberegel gespeichert. "+res.String())
}

func (s *Server) expenseRuleDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteExpenseRule(id); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "ausgaberegel gelöscht", "expense_rule", id, "")
	return s.redirect(w, r, rs, "/rules", "Ausgaberegel gelöscht.")
}

// ---------- EÜR ----------

func (s *Server) euerData(r *http.Request) (*store.EUR, store.Settings, error) {
	settings, err := s.st.Settings()
	if err != nil {
		return nil, settings, err
	}
	year := r.URL.Query().Get("jahr")
	if len(year) != 4 {
		year = time.Now().In(store.Loc).Format("2006")
	}
	e, err := s.st.EUR(year)
	return e, settings, err
}

func (s *Server) euerPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	e, settings, err := s.euerData(r)
	if err != nil {
		return err
	}
	detail := r.URL.Query().Get("ansicht") == "detail"
	return s.render(w, rs, "euer", Page{Title: "EÜR " + e.Year, Nav: "euer", Data: map[string]any{
		"E": e, "Years": yearOptions(), "Settings": settings, "Detail": detail}})
}

func (s *Server) euerCSV(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	e, _, err := s.euerData(r)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="euer-%s.csv"`, e.Year))
	w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	// Spalte „Kategorie“ ist bei Positionszeilen leer; mit ?ansicht=detail folgen die Kategorien je Position.
	detail := r.URL.Query().Get("ansicht") == "detail"
	cw.Write([]string{"Bereich", "EÜR-Position", "Kategorie", "Betrag", "Anzahl"})
	lines := func(area string, ls []store.EURLine) {
		for _, l := range ls {
			cw.Write([]string{area, l.Label, "", money.Format(l.Cents, 2), fmt.Sprint(l.Count)})
			if detail {
				for _, d := range l.Details {
					cw.Write([]string{area, l.Label, d.Label, money.Format(d.Cents, 2), fmt.Sprint(d.Count)})
				}
			}
		}
	}
	lines("Einnahmen", e.Income)
	cw.Write([]string{"Einnahmen", "Summe Betriebseinnahmen", "", money.Format(e.IncomeTotal, 2), ""})
	lines("Ausgaben", e.Expenses)
	cw.Write([]string{"Ausgaben", "Summe Betriebsausgaben", "", money.Format(e.ExpenseTotal, 2), ""})
	cw.Write([]string{"Ergebnis", "Gewinn / Verlust", "", money.Format(e.Profit, 2), ""})
	for _, a := range e.AssetsMissing {
		cw.Write([]string{"Anlagegut ohne AfA (" + a.Problem + ")", a.Number + " " + a.Supplier + " " + a.Description, "", money.Format(a.Basis, 2), ""})
	}
	cw.Flush()
	return cw.Error()
}

func catName(m map[string]store.Category, key string) string {
	if c, ok := m[key]; ok {
		return c.Label
	}
	return key
}

// ---------- Anlageverzeichnis ----------

func (s *Server) assetData(r *http.Request) (*store.AssetRegister, store.Settings, error) {
	settings, err := s.st.Settings()
	if err != nil {
		return nil, settings, err
	}
	year := r.URL.Query().Get("jahr")
	if len(year) != 4 {
		year = time.Now().In(store.Loc).Format("2006")
	}
	reg, err := s.st.AssetRegister(year)
	return reg, settings, err
}

func (s *Server) assetPage(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	reg, settings, err := s.assetData(r)
	if err != nil {
		return err
	}
	return s.render(w, rs, "assets", Page{Title: "Anlageverzeichnis " + reg.Year, Nav: "euer", Data: map[string]any{
		"Reg": reg, "Years": yearOptions(), "Settings": settings}})
}

func (s *Server) assetCSV(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	reg, _, err := s.assetData(r)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="anlageverzeichnis-%s.csv"`, reg.Year))
	w.Write([]byte("\xef\xbb\xbf"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.Write([]string{"Beleg", "Bezeichnung", "Lieferant", "Anschaffung", "Anschaffungskosten", "Abschreibung", "Nutzungsdauer (Jahre)",
		"Buchwert 1.1.", "Zugang", "AfA", "Abgang am", "Restbuchwert Abgang", "Buchwert 31.12."})
	for _, row := range reg.Rows {
		cw.Write([]string{row.Number, row.Description, row.Supplier, row.Acquired, money.Format(row.Basis, 2), assetMethodLabel(row.AssetMethod),
			fmt.Sprint(row.AssetLifeYears), money.Format(row.Opening, 2), money.Format(row.Addition, 2), money.Format(row.AfA, 2),
			row.DisposedOn, money.Format(row.Disposal, 2), money.Format(row.Closing, 2)})
	}
	t := reg.Total
	cw.Write([]string{"Summe", "", "", "", "", "", "", money.Format(t.Opening, 2), money.Format(t.Addition, 2), money.Format(t.AfA, 2),
		"", money.Format(t.Disposal, 2), money.Format(t.Closing, 2)})
	cw.Flush()
	return cw.Error()
}

func assetMethodLabel(m string) string {
	if m == store.AssetPool {
		return "Sammelposten"
	}
	return "linear"
}
