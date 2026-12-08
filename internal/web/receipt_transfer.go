package web

import (
	"net/http"
	"strings"

	"billbird/internal/einvoice"
	"billbird/internal/epc"
	"billbird/internal/store"
)

// Überweisung für einen offenen Ausgabenbeleg vorbereiten: GiroCode (EPC-QR) für die Banking-App.
// Billbird löst keine Zahlung aus (Bankzugang nur lesend); bezahlt wird der Beleg beim Bankabgleich.

// receiptEInvoice liest die erste angehängte E-Rechnung eines Belegs (nil, wenn keine).
func (s *Server) receiptEInvoice(rc *store.Receipt) (*einvoice.Invoice, string) {
	for _, f := range rc.Files {
		if f.Mime == "application/xml" || f.Mime == "application/pdf" {
			_, raw, err := s.st.ReceiptFileData(f.ID)
			if err != nil {
				continue
			}
			if e, _, err := einvoice.Parse(raw); err == nil {
				return e, f.Name
			}
		}
	}
	return nil, ""
}

// receiptTransfer stellt die Überweisung zusammen. IBAN aus der E-Rechnung (gilt für genau diese Rechnung),
// sonst vom Lieferanten; Verwendungszweck: Zahlungsreferenz der E-Rechnung, sonst die Rechnungsnummer des
// Lieferanten, sonst die eigene Belegnummer. Ohne Überweisung erklärt hint, warum (leer = gar nicht anzeigen).
func (s *Server) receiptTransfer(rc *store.Receipt, e *einvoice.Invoice) (*epc.Transfer, string) {
	if rc.ID == 0 || rc.Kind != "expense" || rc.PaidAt != "" || rc.GrossCents <= 0 {
		return nil, ""
	}
	t := &epc.Transfer{Name: rc.Supplier, Cents: rc.GrossCents, Reference: rc.ExternalNo}
	if t.Reference == "" {
		t.Reference = rc.Number
	}
	if rc.SupplierID > 0 {
		if x, err := s.st.Supplier(rc.SupplierID); err == nil {
			t.IBAN = x.IBAN
			if t.Name == "" {
				t.Name = x.Name
			}
		}
	}
	if e != nil {
		if iban := strings.ToUpper(strings.ReplaceAll(e.IBAN, " ", "")); iban != "" && store.ValidIBAN(iban) {
			t.IBAN = iban
		}
		if ref := strings.TrimSpace(e.PaymentRef); ref != "" {
			t.Reference = ref
		}
		// Zahlbetrag der E-Rechnung (z. B. nach Anzahlung), solange der Beleg ihren Gesamtbetrag trägt
		if e.PayableCents > 0 && e.PayableCents != e.GrossCents && rc.GrossCents == e.GrossCents && !e.CreditNote {
			t.Cents = e.PayableCents
		}
	}
	switch {
	case t.IBAN == "":
		return nil, "noiban"
	case !store.ValidIBAN(t.IBAN):
		return nil, "badiban"
	}
	if _, err := epc.Payload(*t); err != nil {
		return nil, "invalid"
	}
	return t, ""
}

// formatIBAN gliedert eine IBAN in Vierergruppen (Anzeige).
func formatIBAN(iban string) string {
	iban = strings.ToUpper(strings.ReplaceAll(iban, " ", ""))
	var b strings.Builder
	for k, c := range iban {
		if k > 0 && k%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// receiptGiroCode liefert den QR-Code als PNG.
func (s *Server) receiptGiroCode(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	rc, err := s.st.Receipt(id)
	if err != nil {
		return err
	}
	e, _ := s.receiptEInvoice(rc)
	t, _ := s.receiptTransfer(rc, e)
	if t == nil {
		http.NotFound(w, r)
		return nil
	}
	png, err := epc.PNG(*t)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
	return nil
}
