package mail

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"mime"
	"net"
	"net/mail"
	"strings"
	"testing"
)

// fakeSMTP nimmt genau eine Nachricht ohne TLS entgegen; rcpts sind die Empfänger des Umschlags.
func fakeSMTP(t *testing.T) (port int, got chan string) {
	port, got, _ = fakeSMTPRcpt(t)
	return port, got
}

func fakeSMTPRcpt(t *testing.T) (port int, got chan string, rcpts chan []string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got = make(chan string, 1)
	rcpts = make(chan []string, 1)
	var rc []string
	go func() {
		conn, err := ln.Accept()
		ln.Close()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		w := func(s string) { conn.Write([]byte(s + "\r\n")) }
		w("220 fake")
		var data strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				w("250 fake")
			case strings.HasPrefix(cmd, "RCPT TO:"):
				rc = append(rc, strings.Trim(strings.TrimSpace(line)[len("RCPT TO:"):], "<>"))
				w("250 ok")
			case strings.HasPrefix(cmd, "DATA"):
				w("354 go")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					data.WriteString(l)
				}
				w("250 ok")
				rcpts <- rc
				got <- data.String()
			case strings.HasPrefix(cmd, "QUIT"):
				w("221 bye")
				return
			default:
				w("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, got, rcpts
}

// Cc steht im Kopf, Bcc nur im Umschlag; doppelte Adressen gehen nur einmal hinaus.
func TestSendCcBcc(t *testing.T) {
	port, got, rcpts := fakeSMTPRcpt(t)
	cfg := Config{Host: "127.0.0.1", Port: port, From: "rechnung@example.com", Mode: "none"}
	err := Send(context.Background(), cfg, Message{To: []string{"kunde@example.org"}, Cc: []string{"buchhaltung@example.org"},
		Bcc: []string{"ich@example.com", "Kunde@example.org"}, Subject: "x", Body: "y"})
	if err != nil {
		t.Fatal(err)
	}
	if r := strings.Join(<-rcpts, " "); r != "kunde@example.org buchhaltung@example.org ich@example.com" {
		t.Errorf("Umschlag: %s", r)
	}
	msg, err := mail.ReadMessage(strings.NewReader(<-got))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Cc") != "buchhaltung@example.org" || msg.Header.Get("Bcc") != "" || strings.Contains(fmt.Sprint(msg.Header), "ich@example.com") {
		t.Errorf("Kopf: %v", msg.Header)
	}
}

func TestParseOptionalAddressList(t *testing.T) {
	if l, err := ParseOptionalAddressList(" , ;"); err != nil || l != nil {
		t.Errorf("leer: %v %v", l, err)
	}
	if _, err := ParseOptionalAddressList("kein-at"); err == nil {
		t.Error("ungültige Adresse angenommen")
	}
	if l, err := ParseOptionalAddressList("a@example.com"); err != nil || len(l) != 1 {
		t.Errorf("eine Adresse: %v %v", l, err)
	}
}

func TestSend(t *testing.T) {
	port, got := fakeSMTP(t)
	cfg := Config{Host: "127.0.0.1", Port: port, From: "rechnung@example.com", FromName: "Müller & Söhne", Mode: "none"}
	err := Send(context.Background(), cfg, Message{
		To: []string{"kunde@example.org"}, Subject: "Rechnung RE-2026-0001\r\nBcc: evil@example.org", Body: "Grüße\nZeile 2",
		Attachments: []Attachment{{Name: "RE-2026-0001.pdf", Mime: "application/pdf", Data: []byte("%PDF-1.4 test")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := <-got
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("Bcc") != "" {
		t.Fatal("Header-Injection möglich")
	}
	subj, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if !strings.HasPrefix(subj, "Rechnung RE-2026-0001") {
		t.Fatal(subj)
	}
	body, _ := io.ReadAll(msg.Body)
	if !strings.Contains(string(body), `filename=RE-2026-0001.pdf`) || !strings.Contains(string(body), "JVBERi0xLjQgdGVzdA==") {
		t.Fatalf("Anhang fehlt:\n%s", body)
	}
}

func TestParseAddressList(t *testing.T) {
	l, err := ParseAddressList("a@example.com; Max <b@example.com>")
	if err != nil || len(l) != 2 || l[1] != "b@example.com" {
		t.Fatal(l, err)
	}
	if _, err := ParseAddressList("kein-mail"); err == nil {
		t.Fatal("ungültige Adresse akzeptiert")
	}
}
