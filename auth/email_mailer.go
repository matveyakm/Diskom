package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

func (a *App) sendEmail(ctx context.Context, to, code string) error {
	if a.cfg.Email.DevLog {
		log.Printf("email login code for %s: %s", to, code)
		return nil
	}

	cfg := a.cfg.Email
	if cfg.SMTPHost == "" {
		return fmt.Errorf("SMTP host is not configured")
	}

	from := cfg.From
	addrFrom, err := mail.ParseAddress(from)
	if err != nil {
		return fmt.Errorf("invalid AUTH_SMTP_FROM: %w", err)
	}
	from = addrFrom.Address
	msg := emailMessage(cfg.From, to, cfg.Subject, code, cfg.LinkTTL)

	addr := net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort))
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()

	tlsConfig := &tls.Config{ServerName: cfg.SMTPHost, MinVersion: tls.VersionTLS12}
	if cfg.SMTPImplicitTLS {
		tlsConn := tls.Client(conn, tlsConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return err
		}
		conn = tlsConn
	}

	client, err := smtp.NewClient(conn, cfg.SMTPHost)
	if err != nil {
		return err
	}
	defer client.Close()

	if !cfg.SMTPImplicitTLS && cfg.SMTPTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf("SMTP server does not support STARTTLS")
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}

	if cfg.SMTPUsername != "" {
		auth := smtp.PlainAuth("", cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPHost)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}

	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func emailMessage(from, to, subject, code string, ttl time.Duration) string {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	body := "Здравствуйте!\r\n\r\n" +
		"Ваш код для входа в «Дисциплинарную комиссию»:\r\n\r\n" +
		code + "\r\n\r\n" +
		"Код действует " + ttl.String() + ". Если вы не запрашивали вход, проигнорируйте это письмо.\r\n"
	header := func(value string) string {
		return strings.NewReplacer("\r", "", "\n", "").Replace(value)
	}

	messageID := ""
	if id, err := randomToken(18); err == nil {
		domain := "localhost"
		if addr, err := mail.ParseAddress(from); err == nil {
			if at := strings.LastIndex(addr.Address, "@"); at >= 0 && at+1 < len(addr.Address) {
				domain = addr.Address[at+1:]
			}
		}
		messageID = "<" + id + "@" + domain + ">"
	}

	msg := "From: " + header(from) + "\r\n" +
		"To: " + header(to) + "\r\n" +
		"Reply-To: " + header(from) + "\r\n"
	if messageID != "" {
		msg += "Message-ID: " + header(messageID) + "\r\n"
	}
	return msg +
		"Subject: " + mime.QEncoding.Encode("UTF-8", header(subject)) + "\r\n" +
		"Date: " + time.Now().Format(time.RFC1123Z) + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" + body
}
