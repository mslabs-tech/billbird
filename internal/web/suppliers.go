package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/store"
)

// Lieferanten: Kontakte zu den Ausgabenbelegen (siehe store/suppliers.go).

func (s *Server) supplierList(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	all := r.URL.Query().Get("archiv") == "1"
	list, err := s.st.Suppliers(all, q, 0)
	if err != nil {
		return err
	}
	return s.render(w, rs, "suppliers", Page{Title: "Lieferanten", Nav: "suppliers", Data: map[string]any{"List": list, "Q": q, "All": all}})
}

func (s *Server) supplierForm(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	x := &store.Supplier{Country: "DE"}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if x, err = s.st.Supplier(id); err != nil {
			return err
		}
	}
	return s.renderSupplier(w, rs, x, nil, "")
}

func (s *Server) renderSupplier(w http.ResponseWriter, rs *reqState, x *store.Supplier, posted map[int64]string, errMsg string) error {
	title := "Neuer Lieferant"
	fields, err := s.contactFields("supplier", x.ID, posted)
	if err != nil {
		return err
	}
	data := map[string]any{"X": x, "Fields": fields}
	if x.ID > 0 {
		title = x.Name
		receipts, err := s.st.Receipts(store.ReceiptFilter{SupplierID: x.ID, Limit: 100})
		if err != nil {
			return err
		}
		others, err := s.st.Suppliers(true, "", 0)
		if err != nil {
			return err
		}
		// Ausgaben je Jahr (brutto, nach Belegdatum) als Überblick
		type year struct {
			Year  string
			Count int
			Gross int64
		}
		var years []year
		all, err := s.st.Receipts(store.ReceiptFilter{SupplierID: x.ID, Limit: -1})
		if err != nil {
			return err
		}
		for _, rc := range all {
			y := rc.Date[:4]
			if len(years) == 0 || years[len(years)-1].Year != y {
				years = append(years, year{Year: y})
			}
			years[len(years)-1].Count++
			years[len(years)-1].Gross += rc.GrossCents
		}
		data["Receipts"], data["Others"], data["Years"], data["More"] = receipts, others, years, x.ReceiptCount > len(receipts)
		if data["Persons"], err = s.st.Persons("supplier", x.ID); err != nil {
			return err
		}
	}
	return s.render(w, rs, "supplier", Page{Title: title, Nav: "suppliers", Error: errMsg, Data: data})
}

func supplierFromForm(r *http.Request, x *store.Supplier) {
	f := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	x.Name, x.Contact, x.Street, x.Zip, x.City, x.Country = f("name"), f("contact"), f("street"), f("zip"), f("city"), f("country")
	x.Email, x.Phone, x.VatID, x.IBAN, x.Notes = f("email"), f("phone"), f("vat_id"), f("iban"), r.FormValue("notes")
	x.Archived = r.FormValue("archived") == "1"
}

func (s *Server) supplierSave(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	x := &store.Supplier{}
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if x, err = s.st.Supplier(id); err != nil {
			return err
		}
	}
	supplierFromForm(r, x)
	values := fieldValuesFromForm(r)
	if err := s.st.CheckFieldValues("supplier", values); err != nil {
		if errors.As(err, new(store.ValidationError)) {
			return s.renderSupplier(w, rs, x, values, err.Error())
		}
		return err
	}
	var err error
	if x.ID == 0 {
		err = s.st.CreateSupplier(x)
	} else {
		err = s.st.UpdateSupplier(x)
	}
	if err != nil {
		if errors.As(err, new(store.ValidationError)) {
			return s.renderSupplier(w, rs, x, values, err.Error())
		}
		return err
	}
	if err := s.st.SaveFieldValues("supplier", x.ID, values); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "lieferant gespeichert", "supplier", x.ID, x.Name)
	return s.redirect(w, r, rs, fmt.Sprintf("/suppliers/%d", x.ID), "Lieferant gespeichert.")
}

func (s *Server) supplierDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := s.st.Supplier(id)
	if err != nil {
		return err
	}
	if err := s.st.DeleteSupplier(id); err != nil {
		if errors.As(err, new(store.ValidationError)) {
			return s.redirect(w, r, rs, fmt.Sprintf("/suppliers/%d", id), err.Error()+".")
		}
		return err
	}
	s.st.Audit(rs.user.Username, "lieferant gelöscht", "supplier", id, x.Name)
	return s.redirect(w, r, rs, "/suppliers", "Lieferant gelöscht.")
}

func (s *Server) supplierMerge(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	src, err := s.st.Supplier(id)
	if err != nil {
		return err
	}
	into := formInt(r, "into")
	dst, err := s.st.Supplier(into)
	if err != nil {
		return s.redirect(w, r, rs, fmt.Sprintf("/suppliers/%d", id), "Bitte den Lieferanten wählen, in den zusammengeführt wird.")
	}
	if err := s.st.MergeSupplier(id, into); err != nil {
		if errors.As(err, new(store.ValidationError)) {
			return s.redirect(w, r, rs, fmt.Sprintf("/suppliers/%d", id), err.Error()+".")
		}
		return err
	}
	s.st.Audit(rs.user.Username, "lieferanten zusammengeführt", "supplier", into, src.Name+" → "+dst.Name)
	return s.redirect(w, r, rs, fmt.Sprintf("/suppliers/%d", into),
		fmt.Sprintf("„%s“ wurde mit „%s“ zusammengeführt; künftige Belege mit dieser Schreibweise landen hier.", src.Name, dst.Name))
}

func (s *Server) supplierAliasDelete(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.st.Supplier(id); err != nil {
		return err
	}
	name := r.FormValue("name")
	if err := s.st.DeleteSupplierAlias(id, name); err != nil {
		return err
	}
	s.st.Audit(rs.user.Username, "lieferant schreibweise entfernt", "supplier", id, name)
	return s.redirect(w, r, rs, fmt.Sprintf("/suppliers/%d", id), "Schreibweise entfernt.")
}
