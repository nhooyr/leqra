package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/mail"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResourceMailerConfiguration(t *testing.T) {
	if mailer, err := loadResourceMailer(func(string) string { return "" }); err != nil || mailer != nil {
		t.Fatalf("empty settings should disable alerts, got mailer %t and error %v", mailer != nil, err)
	}
	values := resourceTestMailerSettings("relay.example.test:465")
	if mailer, err := loadResourceMailer(func(key string) string { return values[key] }); err != nil || mailer == nil ||
		!mailer.implicitTLS {
		t.Fatalf("complete port 465 settings should enable implicit TLS, got mailer %t and error %v", mailer != nil, err)
	}
	for key, value := range values {
		t.Run("only "+key, func(t *testing.T) {
			settings := map[string]string{key: value}
			if mailer, err := loadResourceMailer(func(key string) string { return settings[key] }); mailer != nil || err == nil {
				t.Fatalf("partial settings should fail, got error %v", err)
			}
		})
		t.Run("missing "+key, func(t *testing.T) {
			settings := resourceTestMailerSettings("relay.example.test:465")
			delete(settings, key)
			if mailer, err := loadResourceMailer(func(key string) string { return settings[key] }); mailer != nil || err == nil ||
				!strings.Contains(err.Error(), key) {
				t.Fatalf("expected a missing %s error, got %v", key, err)
			}
		})
	}
	for _, test := range []struct{ key, value string }{
		{"LEQRA_ALERT_TO", "first@example.test, second@example.test"},
		{"LEQRA_ALERT_TO", "owner@example.test\r\nBcc: other@example.test"},
		{"LEQRA_SMTP_ADDR", "relay.example.test"},
		{"LEQRA_SMTP_ADDR", "relay.example.test:65536"},
	} {
		t.Run(test.key+test.value, func(t *testing.T) {
			values := resourceTestMailerSettings("relay.example.test:465")
			values[test.key] = test.value
			if mailer, err := loadResourceMailer(func(key string) string { return values[key] }); mailer != nil || err == nil {
				t.Fatalf("invalid settings should fail, got error %v", err)
			}
		})
	}
}

func TestResourceMailerDeliversAlert(t *testing.T) {
	settings := resourceTestMessageRelay(t, "leqra resource alert", "CPU above 80%\n.second line\n")
	settings["LEQRA_TEST_EMAIL_COMMAND"] = "send"
	if output, err := runResourceMailerCommand(t, settings, false); err != nil || output != "" {
		t.Fatalf("send returned %v with output %q", err, output)
	}
}

func TestResourceMailerCommand(t *testing.T) {
	t.Run("sends one message and exits", func(t *testing.T) {
		settings := resourceTestMessageRelay(t, "[leqra] Test resource alert",
			"This test message uses the same SMTP settings as leqra resource alerts.\n\n")
		output, err := runResourceMailerCommand(t, settings, false, "--test-email")
		if err != nil || output != "Test email accepted by SMTP relay.\n" {
			t.Fatalf("test email command returned %v with output %q", err, output)
		}
	})

	t.Run("requires SMTP settings", func(t *testing.T) {
		output, err := runResourceMailerCommand(t, nil, false, "--test-email")
		if err == nil || !strings.Contains(output, "configure resource alert email before running --test-email") {
			t.Fatalf("expected missing configuration error, got %v with output %q", err, output)
		}
	})

	t.Run("rejects asset check together with email", func(t *testing.T) {
		output, err := runResourceMailerCommand(t, nil, false, "--test-email", "--check-assets")
		if err == nil || !strings.Contains(output, "--test-email and --check-assets cannot be used together") {
			t.Fatalf("expected conflicting flags error, got %v with output %q", err, output)
		}
	})
}

func TestResourceMailerStartup(t *testing.T) {
	// The fixture stops startup at admin address validation after opening its database.
	wantAdminError := "LEQRA_ADMIN_ADDR must be a loopback host:port or off"
	t.Run("allows startup with email disabled", func(t *testing.T) {
		output, err := runResourceMailerCommand(t, nil, true)
		if err == nil || !strings.Contains(output, wantAdminError) {
			t.Fatalf("expected startup to reach the admin listener, got %v with output %q", err, output)
		}
	})
	t.Run("rejects partial settings before opening the database", func(t *testing.T) {
		partial := map[string]string{"LEQRA_ALERT_TO": "owner@example.test"}
		output, err := runResourceMailerCommand(t, partial, false)
		if err == nil || !strings.Contains(output, "missing resource alert email settings: LEQRA_ALERT_FROM") {
			t.Fatalf("expected incomplete configuration to stop startup, got %v with output %q", err, output)
		}
		if output, err := runResourceMailerCommand(t, partial, false, "--check-assets"); err != nil {
			t.Fatalf("asset check returned %v with output %q", err, output)
		}
	})
	t.Run("probes the authenticated relay without sending a message", func(t *testing.T) {
		settings := resourceTestTLSRelay(t, true, func(relay *textproto.Conn) error {
			if err := resourceTestSMTPCommand(relay, "NOOP", "250 ok"); err != nil {
				return err
			}
			return resourceTestSMTPCommand(relay, "QUIT", "221 bye")
		})
		output, err := runResourceMailerCommand(t, settings, true)
		if err == nil || !strings.Contains(output, wantAdminError) {
			t.Fatalf("expected the probe to allow startup, got %v with output %q", err, output)
		}
	})
	t.Run("rejects a relay that closes before greeting", func(t *testing.T) {
		address := resourceTestRelay(t, func(net.Conn) error { return nil })
		output, err := runResourceMailerCommand(t, resourceTestMailerSettings(address), false)
		if err == nil || !strings.Contains(output, "resource alert email startup check: open SMTP session") {
			t.Fatalf("expected failed connection to stop startup, got %v with output %q", err, output)
		}
	})
	t.Run("rejects failed authentication without exposing credentials", func(t *testing.T) {
		settings := resourceTestTLSRelay(t, false, nil)
		output, err := runResourceMailerCommand(t, settings, false)
		if err == nil || !strings.Contains(output, "resource alert email startup check: SMTP authentication failed") ||
			strings.Contains(output, settings["LEQRA_SMTP_PASSWORD"]) {
			t.Fatalf("expected safe authentication failure, got %v with output %q", err, output)
		}
	})
}

func TestResourceMailerCommandProcess(t *testing.T) {
	mode := os.Getenv("LEQRA_TEST_EMAIL_COMMAND")
	if mode == "" {
		return
	}
	if path := os.Getenv("LEQRA_TEST_SMTP_ROOT"); path != "" {
		cert, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(cert) {
			t.Fatal("invalid fixture certificate")
		}
		x509.SetFallbackRoots(roots)
	}
	if mode == "send" {
		mailer, err := loadResourceMailer(os.Getenv)
		if err != nil {
			t.Fatal(err)
		}
		if err := mailer.send(t.Context(), "leqra resource alert", "CPU above 80%\n.second line"); err != nil {
			t.Fatal(err)
		}
		os.Exit(0)
	}
	args := flag.Args()
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
	os.Args = append(os.Args[:1], args...)
	main()
	os.Exit(0)
}

func runResourceMailerCommand(t *testing.T, settings map[string]string, wantDatabase bool, flags ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	dataPath := filepath.Join(t.TempDir(), "data.sqlite")
	args := append([]string{"-test.run=^TestResourceMailerCommandProcess$", "--", "--addr=invalid"}, flags...)
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Env = []string{
		"GODEBUG=x509usefallbackroots=1",
		"LEQRA_TEST_EMAIL_COMMAND=main",
		"LEQRA_DATA=" + dataPath,
		"LEQRA_ADMIN_ADDR=invalid",
	}
	for key, value := range settings {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	output, err := cmd.CombinedOutput()
	_, statErr := os.Stat(dataPath)
	if (wantDatabase && statErr != nil) || (!wantDatabase && !errors.Is(statErr, os.ErrNotExist)) {
		t.Fatalf("database existence should be %t, stat error %v, command error %v, output %q",
			wantDatabase, statErr, err, output)
	}
	return string(output), err
}

func TestResourceMailerRefusesPlaintextCredentials(t *testing.T) {
	address := resourceTestRelay(t, func(conn net.Conn) error {
		relay := textproto.NewConn(conn)
		if err := resourceTestGreeting(relay); err != nil {
			return err
		}
		if _, err := relay.ReadLine(); !errors.Is(err, io.EOF) {
			return errors.New("client should close before attempting authentication")
		}
		return nil
	})
	mailer := resourceTestMailer(t, address)
	if err := mailer.send(t.Context(), "alert", "CPU above 80%"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected a TLS error, got %v", err)
	}
}

func TestResourceMailerCanceledSession(t *testing.T) {
	accepted := make(chan struct{})
	address := resourceTestRelay(t, func(conn net.Conn) error {
		close(accepted)
		relay := textproto.NewConn(conn)
		if _, err := relay.ReadLine(); !errors.Is(err, io.EOF) {
			return fmt.Errorf("relay should see the connection close, got %v", err)
		}
		return nil
	})
	mailer := resourceTestMailer(t, address)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- mailer.send(ctx, "alert", "CPU above 80%") }()
	select {
	case <-accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("relay did not receive the SMTP connection")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled SMTP session reported success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not interrupt the SMTP session")
	}
}

func resourceTestMailer(t *testing.T, address string) *resourceSMTP {
	t.Helper()
	values := resourceTestMailerSettings(address)
	mailer, err := loadResourceMailer(func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	return mailer
}

func resourceTestMailerSettings(address string) map[string]string {
	return map[string]string{
		"LEQRA_ALERT_FROM":    "server@example.test",
		"LEQRA_ALERT_TO":      "owner@example.test",
		"LEQRA_SMTP_ADDR":     address,
		"LEQRA_SMTP_USERNAME": "fixture-user",
		"LEQRA_SMTP_PASSWORD": "fixture-password",
	}
}

func resourceTestMessageRelay(t *testing.T, subject, body string) map[string]string {
	t.Helper()
	return resourceTestTLSRelay(t, true, func(relay *textproto.Conn) error {
		for _, step := range []struct{ command, response string }{
			{"MAIL FROM:<server@example.test>", "250 accepted"},
			{"RCPT TO:<owner@example.test>", "250 accepted"},
			{"DATA", "354 message follows"},
		} {
			if err := resourceTestSMTPCommand(relay, step.command, step.response); err != nil {
				return err
			}
		}
		message, err := mail.ReadMessage(relay.DotReader())
		if err != nil {
			return err
		}
		data, err := io.ReadAll(message.Body)
		if err != nil {
			return err
		}
		if message.Header.Get("From") != "<server@example.test>" || message.Header.Get("To") != "<owner@example.test>" ||
			message.Header.Get("Subject") != subject || string(data) != body {
			return fmt.Errorf("unexpected message headers %v or body %q", message.Header, data)
		}
		if err := relay.PrintfLine("250 queued"); err != nil {
			return err
		}
		return resourceTestSMTPCommand(relay, "QUIT", "221 bye")
	})
}

func resourceTestTLSRelay(t *testing.T, acceptAuth bool, run func(*textproto.Conn) error) map[string]string {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	fixture := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	cert, err := x509.CreateCertificate(rand.Reader, fixture, fixture, publicKey, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "root.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), 0600); err != nil {
		t.Fatal(err)
	}
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{cert}, PrivateKey: privateKey}},
		MinVersion:   tls.VersionTLS12,
	}
	credentials := base64.StdEncoding.EncodeToString([]byte("\x00fixture-user\x00fixture-password"))
	address := resourceTestRelay(t, func(conn net.Conn) error {
		relay := textproto.NewConn(conn)
		if err := relay.PrintfLine("220 localhost ready"); err != nil {
			return err
		}
		if err := resourceTestSMTPCommand(relay, "EHLO localhost", "250-localhost\r\n250 STARTTLS"); err != nil {
			return err
		}
		if err := resourceTestSMTPCommand(relay, "STARTTLS", "220 ready for TLS"); err != nil {
			return err
		}
		relay = textproto.NewConn(tls.Server(conn, tlsConfig))
		if err := resourceTestSMTPCommand(relay, "EHLO localhost", "250-localhost\r\n250 AUTH PLAIN"); err != nil {
			return err
		}
		if acceptAuth {
			if err := resourceTestSMTPCommand(relay, "AUTH PLAIN "+credentials, "235 authenticated"); err != nil {
				return err
			}
			return run(relay)
		}
		if err := resourceTestSMTPCommand(relay, "AUTH PLAIN "+credentials, "535 rejected fixture-password"); err != nil {
			return err
		}
		if err := resourceTestSMTPCommand(relay, "*", "501 AUTH aborted"); err != nil {
			return err
		}
		return resourceTestSMTPCommand(relay, "QUIT", "221 bye")
	})
	settings := resourceTestMailerSettings(address)
	settings["LEQRA_TEST_SMTP_ROOT"] = path
	return settings
}

func resourceTestRelay(t *testing.T, run func(net.Conn) error) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			done <- err
			return
		}
		done <- run(conn)
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return listener.Addr().String()
}

func resourceTestGreeting(relay *textproto.Conn) error {
	if err := relay.PrintfLine("220 localhost ready"); err != nil {
		return err
	}
	return resourceTestSMTPCommand(relay, "EHLO localhost", "250 localhost")
}

func resourceTestSMTPCommand(relay *textproto.Conn, want, reply string) error {
	got, err := relay.ReadLine()
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("SMTP command %q, want %q", got, want)
	}
	return relay.PrintfLine("%s", reply)
}
