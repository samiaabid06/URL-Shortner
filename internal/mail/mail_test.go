package mail

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"strings"
	"testing"
	"time"

	"github.com/samiaabid06/URL-Shortner/internal/config"
)

// Sends through a minimal SMTP server on a real socket and parses the result.
func TestSMTPDeliversCode(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	received := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		fmt.Fprint(conn, "220 test\r\n")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			switch cmd := strings.ToUpper(strings.Fields(line)[0]); cmd {
			case "DATA":
				fmt.Fprint(conn, "354 go\r\n")
				var body strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					body.WriteString(l)
				}
				received <- body.String()
				fmt.Fprint(conn, "250 ok\r\n")
			case "QUIT":
				fmt.Fprint(conn, "221 bye\r\n")
				return
			default:
				fmt.Fprint(conn, "250 ok\r\n")
			}
		}
	}()

	host, port, _ := net.SplitHostPort(ln.Addr().String())
	s := SMTP{config.SMTP{Host: host, Port: port, From: "tiny-url <hello@example.com>"}}
	if err := s.SendCode(context.Background(), "ada@example.com", "482913", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	msg, err := netmail.ReadMessage(strings.NewReader(<-received))
	if err != nil {
		t.Fatal(err)
	}
	if to := msg.Header.Get("To"); to != "<ada@example.com>" {
		t.Errorf("To = %q", to)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr, parts := multipart.NewReader(msg.Body, params["boundary"]), 0
	for {
		p, err := mr.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(quotedprintable.NewReader(p))
		if !strings.Contains(string(body), "482913") {
			t.Errorf("part %d lacks the code", parts)
		}
		parts++
	}
	if parts != 2 {
		t.Errorf("got %d parts, want text and HTML", parts)
	}
}
