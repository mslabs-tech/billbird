package web

import (
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/money"
	"billbird/internal/store"
)

// Artikel als CSV: Export und Import mit denselben Spalten (wie bei Kunden, siehe contactcsv.go).

var articleCSVHead = []string{"Artikelnummer", "Bezeichnung", "Positionstext", "Einheit", "Preis", "Preisart", "Steuersatz (%)", "Archiviert"}

// articleCSVColumns ordnet normalisierte Spaltennamen einem Feld zu. „Preis netto“/„Preis brutto“ legen die
// Preisart fest, wenn es keine Spalte „Preisart“ gibt.
var articleCSVColumns = map[string]string{
	"artikelnummer": "number", "artikelnr": "number", "nummer": "number", "nr": "number", "sku": "number",
	"bezeichnung": "name", "name": "name", "artikel": "name", "artikelname": "name", "kurzbezeichnung": "name", "leistung": "name",
	"positionstext": "description", "beschreibung": "description", "text": "description", "langtext": "description",
	"einheit": "unit", "me": "unit", "mengeneinheit": "unit",
	"preis": "price", "einzelpreis": "price", "vkpreis": "price", "verkaufspreis": "price",
	"preisnetto": "pricenet", "nettopreis": "pricenet", "einzelpreisnetto": "pricenet",
	"preisbrutto": "pricegross", "bruttopreis": "pricegross", "einzelpreisbrutto": "pricegross",
	"preisart":   "pricekind",
	"steuersatz": "rate", "ust": "rate", "ustsatz": "rate", "mwst": "rate", "mwstsatz": "rate", "steuer": "rate",
	"archiviert": "archived",
}

// articleFromCSV liest einen Artikel aus einer Zeile. Steuersatz leer = Vorgabe; bei Kleinunternehmern gilt der
// Preis immer als Endpreis (wie im Formular).
func articleFromCSV(f map[string]string, settings store.Settings) (store.Article, error) {
	a := store.Article{Number: f["number"], Name: f["name"], Description: f["description"], Unit: f["unit"]}
	var err error
	if a.Archived, err = parseYesNo(f["archived"]); err != nil {
		return a, err
	}
	price, gross := f["price"], false
	switch kind := strings.ToLower(f["pricekind"]); kind {
	case "", "netto", "n":
	case "brutto", "b":
		gross = true
	default:
		return a, fmt.Errorf("Preisart: netto oder brutto statt „%s“", f["pricekind"])
	}
	if price == "" && f["pricekind"] == "" {
		switch {
		case f["pricenet"] != "" && f["pricegross"] != "":
			price = f["pricenet"] // beides angegeben: der Nettopreis gilt, die Steuer rechnet Billbird selbst
		case f["pricenet"] != "":
			price = f["pricenet"]
		case f["pricegross"] != "":
			price, gross = f["pricegross"], true
		}
	}
	if price == "" {
		return a, fmt.Errorf("Preis fehlt")
	}
	if a.PriceCents, err = money.Parse(price, 2); err != nil {
		return a, fmt.Errorf("Preis „%s“ ungültig (höchstens zwei Nachkommastellen)", price)
	}
	a.PriceGross = gross || settings.SmallBusiness
	a.RateBP = settings.DefaultTaxRateBP
	if v := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(f["rate"]), "%")); v != "" && !settings.SmallBusiness {
		if a.RateBP, err = money.Parse(v, 2); err != nil {
			return a, fmt.Errorf("Steuersatz „%s“ ungültig", f["rate"])
		}
	}
	return a, nil
}

func (s *Server) articleExport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	list, err := s.st.Articles(true, "")
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(list))
	for _, a := range list {
		kind := "netto"
		if a.PriceGross {
			kind = "brutto"
		}
		rows = append(rows, []string{a.Number, a.Name, a.Description, a.Unit, money.Format(a.PriceCents, 2), kind,
			money.FormatTrim(a.RateBP, 2), yesNo(a.Archived)})
	}
	return writeCSV(w, "artikel.csv", articleCSVHead, rows)
}

func (s *Server) articleImport(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	data, err := readContactUpload(r)
	if err != nil {
		return s.redirect(w, r, rs, "/articles", "Import: "+err.Error())
	}
	rows, unknown, err := readCSV(data, articleCSVColumns, "name", "Bezeichnung")
	if err != nil {
		return s.redirect(w, r, rs, "/articles", "Import: "+err.Error())
	}
	settings, err := s.st.Settings()
	if err != nil {
		return err
	}
	var in []store.ImportArticle
	var bad []store.ImportRowError
	for _, row := range rows {
		a, err := articleFromCSV(row.Fields, settings)
		if err != nil {
			bad = append(bad, store.ImportRowError{Line: row.Line, Msg: err.Error()})
			continue
		}
		in = append(in, store.ImportArticle{Line: row.Line, Article: a})
	}
	if len(bad) > 0 {
		return s.redirect(w, r, rs, "/articles", rowErrors(bad[:min(len(bad), 20)]))
	}
	res, bad, err := s.st.ImportArticles(in)
	if err != nil {
		return err
	}
	if len(bad) > 0 {
		return s.redirect(w, r, rs, "/articles", rowErrors(bad))
	}
	s.st.Audit(rs.user.Username, "artikel importiert", "", 0, fmt.Sprintf("%d angelegt, %d übersprungen", res.Created, len(res.Skipped)))
	return s.redirect(w, r, rs, "/articles", importMessage("Artikel", res, unknown))
}
