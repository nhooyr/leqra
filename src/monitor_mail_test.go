package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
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
	if send, err := loadResourceMailer(func(string) string { return "" }); err != nil || send != nil {
		t.Fatalf("empty settings should disable alerts, got error %v", err)
	}
	for _, test := range []struct{ key, value string }{
		{"LEQRA_ALERT_FROM", ""},
		{"LEQRA_ALERT_TO", "first@example.test, second@example.test"},
		{"LEQRA_ALERT_TO", "owner@example.test\r\nBcc: other@example.test"},
		{"LEQRA_SMTP_ADDR", "relay.example.test"},
		{"LEQRA_SMTP_ADDR", "relay.example.test:65536"},
		{"LEQRA_SMTP_USERNAME", "fixture-user"},
	} {
		t.Run(test.key+test.value, func(t *testing.T) {
			values := map[string]string{"LEQRA_ALERT_FROM": "server@example.test", "LEQRA_ALERT_TO": "owner@example.test"}
			values[test.key] = test.value
			if send, err := loadResourceMailer(func(key string) string { return values[key] }); send != nil || err == nil {
				t.Fatalf("invalid settings should fail, got error %v", err)
			}
		})
	}
}

func TestResourceMailerDeliversAlert(t *testing.T) {
	address := resourceTestMessageRelay(t, "leqra resource alert", "CPU above 80%\n.second line\n")
	send := resourceTestMailer(t, address, false)
	if err := send(t.Context(), "leqra resource alert", "CPU above 80%\n.second line"); err != nil {
		t.Fatal(err)
	}
}

func TestResourceMailerCommand(t *testing.T) {
	if os.Getenv("LEQRA_TEST_EMAIL_COMMAND") == "1" {
		args := flag.Args()
		flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ExitOnError)
		os.Args = append(os.Args[:1], args...)
		main()
		os.Exit(0)
	}

	run := func(t *testing.T, smtpEnv []string, flags ...string) (string, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		dataDir := t.TempDir()
		args := append([]string{"-test.run=^TestResourceMailerCommand$", "--", "--test-email", "--addr=invalid"}, flags...)
		cmd := exec.CommandContext(ctx, os.Args[0], args...)
		cmd.Env = append([]string{
			"LEQRA_TEST_EMAIL_COMMAND=1",
			"LEQRA_DATA=" + filepath.Join(dataDir, "data.sqlite"),
			"LEQRA_ADMIN_ADDR=invalid",
		}, smtpEnv...)
		output, err := cmd.CombinedOutput()
		files, readErr := os.ReadDir(dataDir)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if len(files) != 0 {
			t.Fatalf("test email command created server data: %v", files)
		}
		return string(output), err
	}

	t.Run("sends one message and exits", func(t *testing.T) {
		address := resourceTestMessageRelay(t, "[leqra] Test resource alert",
			"This test message uses the same SMTP settings as leqra resource alerts.\n\n")
		output, err := run(t, []string{
			"LEQRA_ALERT_FROM=server@example.test",
			"LEQRA_ALERT_TO=owner@example.test",
			"LEQRA_SMTP_ADDR=" + address,
		})
		if err != nil || output != "Test email accepted by SMTP relay.\n" {
			t.Fatalf("test email command returned %v with output %q", err, output)
		}
	})

	t.Run("requires SMTP settings", func(t *testing.T) {
		output, err := run(t, nil)
		if err == nil || !strings.Contains(output, "set LEQRA_ALERT_FROM and LEQRA_ALERT_TO") {
			t.Fatalf("expected missing configuration error, got %v with output %q", err, output)
		}
	})

	t.Run("rejects asset check together with email", func(t *testing.T) {
		output, err := run(t, nil, "--check-assets")
		if err == nil || !strings.Contains(output, "--test-email and --check-assets cannot be used together") {
			t.Fatalf("expected conflicting flags error, got %v with output %q", err, output)
		}
	})
}

func TestResourceMailerRefusesPlaintextCredentials(t *testing.T) {
	address := resourceTestRelay(t, func(relay *textproto.Conn) error {
		if err := resourceTestGreeting(relay); err != nil {
			return err
		}
		if _, err := relay.ReadLine(); !errors.Is(err, io.EOF) {
			return errors.New("client should close before attempting authentication")
		}
		return nil
	})
	send := resourceTestMailer(t, address, true)
	if err := send(t.Context(), "alert", "CPU above 80%"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("expected a TLS error, got %v", err)
	}
}

func TestResourceMailerCanceledSession(t *testing.T) {
	accepted := make(chan struct{})
	address := resourceTestRelay(t, func(relay *textproto.Conn) error {
		close(accepted)
		if _, err := relay.ReadLine(); !errors.Is(err, io.EOF) {
			return fmt.Errorf("relay should see the connection close, got %v", err)
		}
		return nil
	})
	send := resourceTestMailer(t, address, false)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- send(ctx, "alert", "CPU above 80%") }()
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

func resourceTestMailer(t *testing.T, address string, authenticated bool) func(context.Context, string, string) error {
	t.Helper()
	values := map[string]string{
		"LEQRA_ALERT_FROM": "server@example.test", "LEQRA_ALERT_TO": "owner@example.test", "LEQRA_SMTP_ADDR": address,
	}
	if authenticated {
		values["LEQRA_SMTP_USERNAME"], values["LEQRA_SMTP_PASSWORD"] = "fixture-user", "fixture-password"
	}
	send, err := loadResourceMailer(func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	return send
}

func resourceTestMessageRelay(t *testing.T, subject, body string) string {
	t.Helper()
	return resourceTestRelay(t, func(relay *textproto.Conn) error {
		if err := resourceTestGreeting(relay); err != nil {
			return err
		}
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

func resourceTestRelay(t *testing.T, run func(*textproto.Conn) error) string {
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
		done <- run(textproto.NewConn(conn))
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
