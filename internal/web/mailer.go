package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"billbird/internal/invoice"
	"billbird/internal/mail"
	"billbird/internal/store"
)

// mailTexts füllt Betreff und Text der Rechnungs-E-Mail aus den Vorlagen.
func mailTexts(inv *store.Invoice, st store.Settings) (subject, body string) {
	r := strings.NewReplacer("{firma}", st.CompanyName, "{kunde}", inv.CustName, "{ansprechpartner}", inv.CustContact)
	return r.Replace(invoice.ReplacePlaceholders(st.EmailSubject, inv)), r.Replace(invoice.ReplacePlaceholders(st.EmailBody, inv))
}

// envelope sind Empfänger und Text einer ausgehenden E-Mail.
type envelope struct {
	To, Cc, Bcc   []string
	Subject, Body string
}

// maxRecipients begrenzt An, Cc und Bcc zusammen (Schutz vor Versehen und Missbrauch).
const maxRecipients = 20

// parseEnvelope liest An, Cc, Bcc, Betreff und Text aus dem Versandformular. Fehlertext für den Nutzer, sonst "".
func parseEnvelope(r *http.Request) (envelope, string) {
	var env envelope
	var err error
	if env.To, err = mail.ParseAddressList(r.FormValue("to")); err != nil {
		return env, err.Error()
	}
	if env.Cc, err = mail.ParseOptionalAddressList(r.FormValue("cc")); err != nil {
		return env, "Cc: " + err.Error()
	}
	if env.Bcc, err = mail.ParseOptionalAddressList(r.FormValue("bcc")); err != nil {
		return env, "Bcc: " + err.Error()
	}
	if len(env.To)+len(env.Cc)+len(env.Bcc) > maxRecipients {
		return env, fmt.Sprintf("höchstens %d Empfänger insgesamt", maxRecipients)
	}
	env.Subject, env.Body = strings.TrimSpace(r.FormValue("subject")), r.FormValue("body")
	if env.Subject == "" {
		return env, "Betreff fehlt."
	}
	return env, ""
}

// recipientsText fasst die Empfänger für Meldungen zusammen.
func (e envelope) recipientsText() string {
	t := strings.Join(e.To, ", ")
	if len(e.Cc) > 0 {
		t += " (Cc: " + strings.Join(e.Cc, ", ") + ")"
	}
	return t
}

// deliver verschickt eine E-Mail mit Anhängen und schreibt sie ins Versandprotokoll (auch wenn es scheitert).
// entry nennt Dokumentart und -bezug; Empfänger, Betreff und Anhänge ergänzt deliver. Ist in den Einstellungen
// „Kopie an mich“ gesetzt, geht eine Blindkopie an die eigene Adresse.
func (s *Server) deliver(ctx context.Context, st store.Settings, env envelope, atts []mail.Attachment, entry store.EmailLog) error {
	cfg := s.cfg.Mail
	if cfg.FromName == "" {
		cfg.FromName = st.CompanyName
	}
	bcc := env.Bcc
	if st.EmailBCC && st.Email != "" {
		bcc = append(append([]string{}, bcc...), st.Email)
	}
	names := make([]string, len(atts))
	for k, a := range atts {
		names[k] = a.Name
	}
	entry.Recipient, entry.Cc, entry.Bcc = strings.Join(env.To, ", "), strings.Join(env.Cc, ", "), strings.Join(bcc, ", ")
	entry.Subject, entry.Attachments = env.Subject, strings.Join(names, ", ")
	// {link} im Text: neuer Portal-Link zum Dokument (siehe portal.go); scheitert der Versand, wird er widerrufen
	revoke, err := s.fillPortalLink(&env, entry)
	if err == nil {
		msg := mail.Message{To: env.To, Cc: env.Cc, Bcc: bcc, Subject: env.Subject, Body: env.Body, ReplyTo: st.Email, Attachments: atts}
		if err = mail.Send(ctx, cfg, msg); err != nil {
			revoke()
		}
	}
	if err != nil {
		entry.Error = err.Error()
	}
	if lerr := s.st.LogEmail(entry); lerr != nil && err == nil {
		return fmt.Errorf("versendet, aber nicht protokolliert: %w", lerr)
	}
	return err
}

// sendInvoice verschickt eine festgeschriebene Rechnung mit PDF und E-Rechnung im Anhang.
func (s *Server) sendInvoice(ctx context.Context, inv *store.Invoice, env envelope, actor string) error {
	if inv.IsDraft() {
		return errors.New("Entwürfe können nicht versendet werden")
	}
	pdf, xml, err := s.st.Documents(inv.ID)
	if err != nil {
		return err
	}
	st, err := s.st.Settings()
	if err != nil {
		return err
	}
	atts := []mail.Attachment{
		{Name: safeFilename(inv.Number) + ".pdf", Mime: "application/pdf", Data: pdf},
		{Name: safeFilename(inv.Number) + ".xml", Mime: "application/xml", Data: xml},
	}
	// Stundennachweis als weitere Anlage, wenn mit der Rechnung Zeiten abgerechnet wurden
	if ts, err := s.st.TimesheetPDF(inv.ID); err == nil {
		atts = append(atts, mail.Attachment{Name: "Stundennachweis-" + safeFilename(inv.Number) + ".pdf", Mime: "application/pdf", Data: ts})
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := s.deliver(ctx, st, env, atts, store.EmailLog{DocKind: "invoice", InvoiceID: inv.ID, Actor: actor}); err != nil {
		return err
	}
	s.st.MarkSent(inv.ID)
	s.st.Audit(actor, "per e-mail versendet", "invoice", inv.ID, env.recipientsText())
	return nil
}

func (s *Server) invoiceSend(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	inv, err := s.st.Invoice(id)
	if err != nil {
		return err
	}
	back := fmt.Sprintf("/invoices/%d", id)
	env, msg := parseEnvelope(r)
	if msg != "" {
		return s.redirect(w, r, rs, back, "Nicht versendet: "+msg)
	}
	if err := s.sendInvoice(r.Context(), inv, env, rs.user.Username); err != nil {
		return s.redirect(w, r, rs, back, "Versand fehlgeschlagen: "+err.Error())
	}
	return s.redirect(w, r, rs, back, "Rechnung an "+env.recipientsText()+" versendet.")
}

func (s *Server) settingsTestMail(w http.ResponseWriter, r *http.Request, rs *reqState) error {
	st, err := s.st.Settings()
	if err != nil {
		return err
	}
	to := strings.TrimSpace(r.FormValue("to"))
	if to == "" {
		to = st.Email
	}
	addrs, err := mail.ParseAddressList(to)
	if err != nil {
		return s.redirect(w, r, rs, "/settings", "Testmail: "+err.Error())
	}
	cfg := s.cfg.Mail
	if cfg.FromName == "" {
		cfg.FromName = st.CompanyName
	}
	err = mail.Send(r.Context(), cfg, mail.Message{To: addrs, Subject: "Testnachricht von Billbird",
		Body: "Diese Testnachricht bestätigt, dass der E-Mail-Versand von Billbird funktioniert."})
	if err != nil {
		return s.redirect(w, r, rs, "/settings", "Testmail fehlgeschlagen: "+err.Error())
	}
	return s.redirect(w, r, rs, "/settings", "Testmail an "+addrs[0]+" versendet.")
}
