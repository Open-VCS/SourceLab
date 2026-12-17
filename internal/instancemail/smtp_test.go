package instancemail

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/testfixture"
)

func TestSMTPTestDeliveryVerifiesTLSAndHasExactRecipient(t *testing.T) {
	for _, mode := range []string{ModeSTARTTLS, ModeImplicitTLS} {
		t.Run(mode, func(t *testing.T) {
			relay := testfixture.StartSMTPRelay(t, testfixture.SMTPRelayOptions{Implicit: mode == ModeImplicitTLS, STARTTLS: mode == ModeSTARTTLS})
			settings := Settings{
				Address: relay.Address, TLSMode: mode, From: "forge@example.test",
				User: "private-user", Secret: "private-secret", CAFile: relay.CAFile,
			}
			if err := SendTest(t.Context(), settings, "owner@example.test"); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-relay.Messages:
				if got.From != "MAIL FROM:<forge@example.test>" || got.To != "RCPT TO:<owner@example.test>" ||
					!strings.Contains(got.Data, "To: owner@example.test\n") || strings.Contains(got.Data, "private") {
					t.Fatalf("unexpected SMTP envelope or data: %+v", got)
				}
			case <-time.After(time.Second):
				t.Fatal("relay did not receive the test")
			}
			for len(relay.Commands) != 0 {
				cmd := <-relay.Commands
				if strings.HasPrefix(cmd, "false:") && cmd != "false:EHLO" && cmd != "false:STARTTLS" {
					t.Fatalf("unencrypted SMTP application command %s", cmd)
				}
			}
		})
	}
}

func TestSMTPRejectsUnverifiedTLSAndRedactsRelayErrors(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts testfixture.SMTPRelayOptions
		mode string
		err  error
	}{
		{"no downgrade", testfixture.SMTPRelayOptions{}, ModeSTARTTLS, ErrTLS},
		{"wrong identity", testfixture.SMTPRelayOptions{Implicit: true, ServerName: "wrong.example.test"}, ModeImplicitTLS, ErrTLS},
		{"redacted auth", testfixture.SMTPRelayOptions{Implicit: true, RejectAuth: true}, ModeImplicitTLS, ErrAuth},
	} {
		t.Run(tt.name, func(t *testing.T) {
			relay := testfixture.StartSMTPRelay(t, tt.opts)
			settings := Settings{Address: relay.Address, TLSMode: tt.mode, From: "forge@example.test", User: "private-user", Secret: "private-secret", CAFile: relay.CAFile}
			err := SendTest(t.Context(), settings, "owner@example.test")
			if !errors.Is(err, tt.err) || strings.Contains(err.Error(), "private-") {
				t.Fatalf("unredacted or unexpected response: %v", err)
			}
			for len(relay.Commands) != 0 {
				cmd := <-relay.Commands
				if strings.Contains(cmd, ":MAIL") || cmd == "false:AUTH" {
					t.Fatalf("TLS/auth failure sent mail or credentials: %s", cmd)
				}
			}
			select {
			case message := <-relay.Messages:
				t.Fatalf("rejected delivery emitted a message: %+v", message)
			default:
			}
		})
	}
	if err := ValidateMailbox("owner@example.test\r\nBcc: other@example.test"); !errors.Is(err, ErrAddress) {
		t.Fatalf("header string accepted: %v", err)
	}
}

func TestWatchedIssueExplicitSTARTTLSReplyAndCertificateFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options testfixture.SMTPRelayOptions
		want    DeliveryOutcome
	}{
		{"explicit temporary reply", testfixture.SMTPRelayOptions{STARTTLS: true, StartTLSReply: "454 try TLS later"}, Temporary},
		{"explicit permanent reply", testfixture.SMTPRelayOptions{STARTTLS: true, StartTLSReply: "554 TLS rejected"}, Permanent},
		{"certificate mismatch", testfixture.SMTPRelayOptions{STARTTLS: true, ServerName: "wrong.example.test"}, Permanent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			relay := testfixture.StartSMTPRelay(t, tc.options)
			settings := Settings{Address: relay.Address, TLSMode: ModeSTARTTLS, From: "forge@example.test",
				User: "private-user", Secret: "private-secret", CAFile: relay.CAFile}
			outcome := SendWatchedIssue(t.Context(), settings, "reader@example.test", "https://forge.example.test", "f331ce88-2da1-4cae-ad6a-6bf625e17a90", func() bool {
				t.Error("failed STARTTLS negotiated a message")
				return false
			})
			if outcome != tc.want {
				t.Fatalf("delivery classification = %v, want %v", outcome, tc.want)
			}
			for len(relay.Commands) != 0 {
				if command := <-relay.Commands; command != "false:EHLO" && command != "false:STARTTLS" {
					t.Fatalf("unsuccessful STARTTLS continued with %s", command)
				}
			}
			select {
			case <-relay.Messages:
				t.Fatal("unsuccessful STARTTLS sent a message")
			default:
			}
		})
	}
}
