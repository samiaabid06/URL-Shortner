// Package mail delivers sign-in codes over SMTP, or to the server log in
// development.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/samiaabid06/URL-Shortner/internal/config"
)

// Sender delivers a sign-in code to an address.
type Sender interface {
	SendCode(ctx context.Context, to, code string, validFor time.Duration) error
}

// Console writes codes to the server log. It never proves that an address can
// receive mail, so it is for development only.
type Console struct{ Log *slog.Logger }

func (c Console) SendCode(_ context.Context, to, code string, _ time.Duration) error {
	c.Log.Info("DEVELOPMENT sign-in code (no email was sent)", "email", to, "code", code)
	return nil
}

// SMTP sends real email through any SMTP provider.
type SMTP struct{ Config config.SMTP }

func (s SMTP) SendCode(ctx context.Context, to, code string, validFor time.Duration) error {
	from, err := netmail.ParseAddress(s.Config.From)
	if err != nil {
		return fmt.Errorf("SMTP_FROM: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	addr := net.JoinHostPort(s.Config.Host, s.Config.Port)
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	tlsConfig := &tls.Config{ServerName: s.Config.Host}
	if s.Config.Port == "465" {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, s.Config.Host)
	if err != nil {
		return err
	}
	defer client.Close()

	if s.Config.Port != "465" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsConfig); err != nil {
				return err
			}
		} else if ip := net.ParseIP(s.Config.Host); s.Config.Host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return errors.New("the SMTP server does not offer TLS; refusing to send a sign-in code in the clear")
		}
	}
	if s.Config.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.Config.Username, s.Config.Password, s.Config.Host)); err != nil {
			return err
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(message(from, to, code, validFor)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func message(from *netmail.Address, to, code string, validFor time.Duration) []byte {
	minutes := int(validFor.Minutes())
	text := fmt.Sprintf("Your tiny-url sign-in code is %s\r\n\r\nIt works once and expires in %d minutes.\r\nIf you didn't ask for it, you can ignore this email.\r\n", code, minutes)
	html := fmt.Sprintf(`<!doctype html><html><body style="margin:0;padding:32px 16px;background:#f4f7f5;font-family:Arial,sans-serif;color:#0f3a33">
<table role="presentation" width="100%%"><tr><td align="center">
<table role="presentation" width="440" style="max-width:100%%;background:#ffffff;border-radius:16px"><tr><td style="padding:32px">
<p style="margin:0 0 24px;font-size:18px;font-weight:bold">tiny-url</p>
<p style="margin:0 0 12px;font-size:16px">Enter this code to sign in:</p>
<p style="margin:0 0 20px;font-size:34px;font-weight:bold;letter-spacing:8px">%s</p>
<p style="margin:0;font-size:14px;line-height:1.5;color:#4d6660">It works once and expires in %d minutes. If you didn't ask for it, you can ignore this email.</p>
</td></tr></table></td></tr></table></body></html>`, code, minutes)

	boundary := rand.Text()
	domain := from.Address[strings.LastIndexByte(from.Address, '@')+1:]
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: <%s>\r\nSubject: Your tiny-url sign-in code\r\n", from, to)
	fmt.Fprintf(&b, "Date: %s\r\nMessage-ID: <%s@%s>\r\n", time.Now().Format(time.RFC1123Z), rand.Text(), domain)
	fmt.Fprintf(&b, "MIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)
	for _, part := range []struct{ kind, body string }{{"plain", text}, {"html", html}} {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: text/%s; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", boundary, part.kind)
		qp := quotedprintable.NewWriter(&b)
		io.WriteString(qp, part.body)
		qp.Close()
		b.WriteString("\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes()
}
