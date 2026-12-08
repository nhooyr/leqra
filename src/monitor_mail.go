package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

type resourceSMTP struct {
	address, host      string
	implicitTLS        bool
	from, to           *mail.Address
	username, password string
}

func loadResourceMailer(getenv func(string) string) (func(context.Context, string, string) error, error) {
	to, from := getenv("LEQRA_ALERT_TO"), getenv("LEQRA_ALERT_FROM")
	address := strings.TrimSpace(getenv("LEQRA_SMTP_ADDR"))
	username, password := getenv("LEQRA_SMTP_USERNAME"), getenv("LEQRA_SMTP_PASSWORD")
	if to == "" && from == "" && address == "" && username == "" && password == "" {
		return nil, nil
	}
	if (username == "") != (password == "") {
		return nil, errors.New("LEQRA_SMTP_USERNAME and LEQRA_SMTP_PASSWORD must be set together")
	}
	sender, err := resourceMailbox("LEQRA_ALERT_FROM", from)
	if err != nil {
		return nil, err
	}
	recipient, err := resourceMailbox("LEQRA_ALERT_TO", to)
	if err != nil {
		return nil, err
	}
	if address == "" {
		address = "127.0.0.1:25"
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return nil, errors.New("LEQRA_SMTP_ADDR must be an SMTP host:port")
	}
	portNumber, err := strconv.ParseUint(port, 10, 16)
	if err != nil || portNumber == 0 {
		return nil, errors.New("LEQRA_SMTP_ADDR must include a port from 1 to 65535")
	}
	return (resourceSMTP{
		address: address, host: host, implicitTLS: portNumber == 465,
		from: sender, to: recipient, username: username, password: password,
	}).send, nil
}

func resourceMailbox(key, value string) (*mail.Address, error) {
	if !strings.ContainsAny(value, "\r\n") {
		if address, err := mail.ParseAddress(value); err == nil {
			return address, nil
		}
	}
	return nil, fmt.Errorf("%s must contain one email address", key)
}

func (s resourceSMTP) send(ctx context.Context, subject, body string) error {
	if strings.ContainsAny(subject, "\r\n") {
		return errors.New("alert subject must be a single line")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.address)
	if err != nil {
		return fmt.Errorf("connect to SMTP relay: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("set SMTP connection deadline: %w", err)
	}

	config := &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
	var connection net.Conn = conn
	if s.implicitTLS {
		connection = tls.Client(conn, config)
	}
	client, err := smtp.NewClient(connection, s.host)
	if err != nil {
		return fmt.Errorf("open SMTP session: %w", err)
	}
	if !s.implicitTLS {
		if supported, _ := client.Extension("STARTTLS"); supported {
			if err := client.StartTLS(config); err != nil {
				return fmt.Errorf("secure SMTP session: %w", err)
			}
		} else if !conn.RemoteAddr().(*net.TCPAddr).IP.IsLoopback() || s.username != "" {
			return errors.New("SMTP relay must support STARTTLS outside unauthenticated loopback connections")
		}
	}
	if s.username != "" {
		if err := client.Auth(smtp.PlainAuth("", s.username, s.password, s.host)); err != nil {
			// An SMTP reply to AUTH can echo authentication data.
			return errors.New("SMTP authentication failed")
		}
	}
	if err := client.Mail(s.from.Address); err != nil {
		return fmt.Errorf("set alert sender: %w", err)
	}
	if err := client.Rcpt(s.to.Address); err != nil {
		return fmt.Errorf("set alert recipient: %w", err)
	}
	message, err := client.Data()
	if err != nil {
		return fmt.Errorf("open SMTP message: %w", err)
	}
	if _, err := fmt.Fprintf(message,
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n",
		s.from, s.to, mime.QEncoding.Encode("UTF-8", subject), time.Now().Format(time.RFC1123Z), body); err != nil {
		return fmt.Errorf("write SMTP message: %w", err)
	}
	if err := message.Close(); err != nil {
		return fmt.Errorf("submit SMTP message: %w", err)
	}
	// A successful DATA response has already accepted the alert for delivery.
	_ = client.Quit()
	return nil
}
