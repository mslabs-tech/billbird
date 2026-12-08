package invoice

import (
	"billbird/internal/pdfa"
	"billbird/internal/store"
)

// RenderQuote erzeugt beim Ausstellen das PDF des Angebots (gleiches Briefformat wie die Rechnung, PDF/A-3b ohne
// E-Rechnung – ein Angebot ist keine Rechnung).
func RenderQuote(q *store.Quote, s store.Settings) ([]byte, error) {
	raw, err := renderPDF(&q.Invoice, s, false, nil)
	if err != nil {
		return nil, err
	}
	return pdfa.Convert(raw, pdfa.Meta{Title: "Angebot " + q.Number, Author: s.CompanyName, Created: createdAt(q.FinalizedAt)})
}
