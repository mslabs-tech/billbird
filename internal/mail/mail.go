// Package mail versendet E-Mails über SMTP (STARTTLS, TLS oder lokales Relay).
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string // Absenderadresse
	FromName string
	Mode     string // starttls (Standard, Port 587) | tls (Port 465) | none (nur lokales Relay)
}

func (c Config) Enabled() bool { return c.Host != "" && c.From != "" }

type Attachment struct {
	Name string
	Mime string
	Data []byte
}

type Message struct {
	To          []string
	Cc          []string // sichtbare Kopie
	Bcc         []string // Blindkopie: nur im SMTP-Umschlag, nie im Kopf
	ReplyTo     string
	Subject     string
	Body        string
	Attachments []Attachment
}

// ParseAddressList prüft eine kommagetrennte Liste von E-Mail-Adressen.
func ParseAddressList(s string) ([]string, error) {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' }) {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		a, err := mail.ParseAddress(p)
		if err != nil {
			return nil, fmt.Errorf("ungültige E-Mail-Adresse: %s", p)
		}
		out = append(out, a.Address)
	}
	if len(out) == 0 {
		return nil, errors.New("keine Empfängeradresse")
	}
	return out, nil
}

func singleLine(s string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("\r", " ", "\n", " ").Replace(s)), " ")
}

// Recipients sind alle Empfänger des SMTP-Umschlags (An, Cc, Bcc), jede Adresse nur einmal
// (Groß-/Kleinschreibung egal).
func (m Message) Recipients() []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{m.To, m.Cc, m.Bcc} {
		for _, a := range list {
			k := strings.ToLower(a)
			if !seen[k] {
				seen[k] = true
				out = append(out, a)
			}
		}
	}
	return out
}

// ParseOptionalAddressList ist ParseAddressList, erlaubt aber eine leere Liste (z. B. für Cc und Bcc).
func ParseOptionalAddressList(s string) ([]string, error) {
	if strings.TrimSpace(strings.NewReplacer(",", "", ";", "").Replace(s)) == "" {
		return nil, nil
	}
	return ParseAddressList(s)
}

// Build erzeugt die MIME-Nachricht.
func Build(cfg Config, m Message) ([]byte, error) {
	from := mail.Address{Name: cfg.FromName, Address: cfg.From}
	var b bytes.Buffer
	boundary := randHex(16)
	domain := cfg.From[strings.LastIndex(cfg.From, "@")+1:]
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	h("From", from.String())
	h("To", strings.Join(m.To, ", "))
	if len(m.Cc) > 0 {
		h("Cc", strings.Join(m.Cc, ", "))
	}
	if m.ReplyTo != "" {
		h("Reply-To", m.ReplyTo)
	}
	h("Subject", mime.QEncoding.Encode("utf-8", singleLine(m.Subject)))
	h("Date", time.Now().Format(time.RFC1123Z))
	h("Message-ID", "<"+randHex(12)+"@"+domain+">")
	h("MIME-Version", "1.0")
	h("Content-Type", `multipart/mixed; boundary="`+boundary+`"`)
	b.WriteString("\r\n")

	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", boundary)
	qp := quotedprintable.NewWriter(&b)
	qp.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(m.Body, "\r\n", "\n"), "\n", "\r\n")))
	qp.Close()
	b.WriteString("\r\n")

	for _, a := range m.Attachments {
		fmt.Fprintf(&b, "--%s\r\n", boundary)
		h("Content-Type", mime.FormatMediaType(a.Mime, map[string]string{"name": a.Name}))
		h("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.Name}))
		h("Content-Transfer-Encoding", "base64")
		b.WriteString("\r\n")
		enc := base64.StdEncoding.EncodeToString(a.Data)
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes(), nil
}

func randHex(n int) string {
	buf := make([]byte, n)
	rand.Read(buf)
	return hex.EncodeToString(buf)
}

// Send liefert die Nachricht beim konfigurierten SMTP-Server ein.
func Send(ctx context.Context, cfg Config, m Message) error {
	if !cfg.Enabled() {
		return errors.New("E-Mail-Versand ist nicht eingerichtet (ERP_SMTP_HOST, ERP_SMTP_FROM)")
	}
	msg, err := Build(cfg, m)
	if err != nil {
		return err
	}
	port := cfg.Port
	mode := cfg.Mode
	if mode == "" {
		mode = "starttls"
	}
	if port == 0 {
		port = map[string]int{"tls": 465, "starttls": 587, "none": 25}[mode]
	}
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(port))
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	d := &net.Dialer{Timeout: 20 * time.Second}
	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	switch mode {
	case "tls":
		conn, err = (&tls.Dialer{NetDialer: d, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	case "starttls", "none":
		conn, err = d.DialContext(ctx, "tcp", addr)
	default:
		return fmt.Errorf("unbekannter SMTP-Modus %q", mode)
	}
	if err != nil {
		return fmt.Errorf("SMTP-Verbindung: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("SMTP: %w", err)
	}
	defer c.Close()
	if mode == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return errors.New("SMTP-Server bietet kein STARTTLS an")
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if cfg.User != "" {
		if err := c.Auth(smtp.PlainAuth("", cfg.User, cfg.Password, cfg.Host)); err != nil {
			return fmt.Errorf("SMTP-Anmeldung: %w", err)
		}
	}
	if err := c.Mail(cfg.From); err != nil {
		return fmt.Errorf("SMTP MAIL FROM: %w", err)
	}
	for _, r := range m.Recipients() {
		if err := c.Rcpt(r); err != nil {
			return fmt.Errorf("Empfänger %s abgelehnt: %w", r, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("SMTP DATA: %w", err)
	}
	return c.Quit()
}
