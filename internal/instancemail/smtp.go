// Package instancemail sends operator-authorized instance mail over SMTP.
package instancemail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"strings"
	"time"
)

const (
	ModeSTARTTLS    = "starttls"
	ModeImplicitTLS = "implicit"
	deliveryTimeout = 12 * time.Second
	trustLimit      = 2 << 20
)

var (
	ErrVerificationCode = errors.New("invalid email verification code")
	ErrAddress          = errors.New("invalid single SMTP mailbox")
	ErrTrust            = errors.New("SMTP trust bundle is unavailable or invalid")
	ErrConnect          = errors.New("could not connect to the SMTP relay")
	ErrTLS              = errors.New("could not establish verified TLS with the SMTP relay")
	ErrAuth             = errors.New("SMTP authentication is unavailable or rejected")
	ErrRejected         = errors.New("SMTP relay did not confirm acceptance")
)

type Settings struct {
	Address string
	TLSMode string
	From    string
	User    string
	Secret  string
	CAFile  string
}

// ValidateMailbox restricts mail headers and envelopes to a single bare ASCII
// address. SourceLab neither speaks SMTPUTF8 nor accepts caller-supplied headers.
func ValidateMailbox(value string) error {
	if len(value) > 254 || strings.ContainsAny(value, " \t<>\\\r\n") {
		return ErrAddress
	}
	for _, c := range value {
		if c < 33 || c > 126 {
			return ErrAddress
		}
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Name != "" || parsed.Address != value {
		return ErrAddress
	}
	return nil
}

func readRoots(path string) (*x509.CertPool, error) {
	if path == "" {
		return nil, nil // system trust
	}
	stat, err := os.Stat(path)
	if err != nil || !stat.Mode().IsRegular() {
		return nil, ErrTrust
	}
	in, err := os.Open(path)
	if err != nil {
		return nil, ErrTrust
	}
	defer in.Close()
	stat, err = in.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		return nil, ErrTrust
	}
	certs, err := io.ReadAll(io.LimitReader(in, trustLimit+1))
	pool := x509.NewCertPool()
	if err != nil || len(certs) > trustLimit || !pool.AppendCertsFromPEM(certs) {
		return nil, ErrTrust
	}
	return pool, nil
}

// SendTest requests exactly one stable message to the confirmed recipient.
// Returned errors are fixed messages: SMTP servers may echo credentials or
// recipient values in their replies, so those replies never leave this package.
// A nil result means the relay acknowledged DATA, not inbox delivery.
func SendTest(ctx context.Context, settings Settings, recipient string) error {
	return send(ctx, settings, recipient, "SourceLab SMTP test",
		"This test message was requested from SourceLab instance settings.\r\nNo action is required.\r\n")
}

// SendEmailVerification delivers a single code, never an externally supplied
// subject, URL, or header.
func SendEmailVerification(ctx context.Context, settings Settings, recipient, code string) error {
	if !ValidVerificationCode(code) {
		return ErrVerificationCode
	}
	return send(ctx, settings, recipient, "Verify your SourceLab email",
		"A SourceLab account requested email verification. Enter this code in your signed-in SourceLab Preferences:\r\n\r\n"+
			code+"\r\n\r\nIf you did not request this code, ignore this message. Do not share it.\r\n")
}

func ValidVerificationCode(code string) bool {
	// The wire format is a canonical, unpadded base64url-encoded 256-bit value.
	const bytes = 32
	if len(code) != base64.RawURLEncoding.EncodedLen(bytes) {
		return false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(code)
	return err == nil && len(raw) == bytes && base64.RawURLEncoding.EncodeToString(raw) == code
}

func send(ctx context.Context, settings Settings, recipient, subject, body string) error {
	return sendMessage(ctx, settings, recipient, subject, body, nil)
}

func sendMessage(ctx context.Context, settings Settings, recipient, subject, body string, fence *deliveryFence) error {
	if ValidateMailbox(settings.From) != nil || ValidateMailbox(recipient) != nil {
		return ErrAddress
	}
	host, _, err := net.SplitHostPort(settings.Address)
	if err != nil || host == "" {
		return ErrConnect
	}
	if settings.TLSMode != ModeSTARTTLS && settings.TLSMode != ModeImplicitTLS {
		return ErrTLS
	}
	roots, err := readRoots(settings.CAFile)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", settings.Address)
	if err != nil {
		return relayError(ErrConnect, err, false)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return ErrConnect
	}
	raw := conn
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()

	tlsConfig := &tls.Config{ServerName: host, RootCAs: roots, MinVersion: tls.VersionTLS12}
	if settings.TLSMode == ModeImplicitTLS {
		secured := tls.Client(conn, tlsConfig)
		if err := secured.HandshakeContext(ctx); err != nil {
			return ErrTLS
		}
		conn = secured
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return relayError(ErrConnect, err, false)
	}
	defer client.Close()
	if settings.TLSMode == ModeSTARTTLS {
		supported, _ := client.Extension("STARTTLS")
		if !supported {
			return ErrTLS
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			// An explicit SMTP refusal can be retried without downgrading.
			// Certificate, handshake, and protocol failures remain terminal.
			var status *textproto.Error
			if errors.As(err, &status) && status.Code >= 400 && status.Code <= 599 {
				return relayError(ErrTLS, err, false)
			}
			return ErrTLS
		}
	}
	// Refuse all SMTP authentication and mail commands until the connection
	// has a verified peer chain, even for localhost or trusted private relays.
	state, secure := client.TLSConnectionState()
	if !secure || !state.HandshakeComplete || len(state.VerifiedChains) == 0 {
		return ErrTLS
	}
	if settings.User != "" || settings.Secret != "" {
		if settings.User == "" || settings.Secret == "" {
			return ErrAuth
		}
		if err := client.Auth(smtp.PlainAuth("", settings.User, settings.Secret, host)); err != nil {
			return relayError(ErrAuth, err, false)
		}
	}
	if err := client.Mail(settings.From); err != nil {
		return relayError(ErrRejected, err, false)
	}
	if err := client.Rcpt(recipient); err != nil {
		return relayError(ErrRejected, err, false)
	}
	writer, err := client.Data()
	if err != nil {
		return relayError(ErrRejected, err, false)
	}
	messageID := ""
	if fence != nil {
		messageID = "Message-ID: <" + fence.messageID + ">\r\n"
	}
	if _, err := fmt.Fprintf(writer,
		"From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n%sMIME-Version: 1.0\r\nContent-Type: text/plain; charset=us-ascii\r\n\r\n%s",
		settings.From, recipient, subject, time.Now().UTC().Format(time.RFC1123Z), messageID, body); err != nil {
		return relayError(ErrRejected, err, false)
	}
	if fence != nil && !fence.commit() {
		// Do not close the DATA writer. Closing the socket discards a
		// partially transmitted message without sending the terminator.
		return deliveryError{ErrRejected, Abandoned}
	}
	if err := writer.Close(); err != nil {
		return relayError(ErrRejected, err, true)
	}
	// DATA acceptance already completed; a failure to QUIT must not invite
	// retries that could result in duplicate mail.
	return nil
}
