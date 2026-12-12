// Package instancemail sends operator-authorized instance mail over SMTP.
package instancemail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"net/smtp"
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
	ErrAddress  = errors.New("invalid single SMTP mailbox")
	ErrTrust    = errors.New("SMTP trust bundle is unavailable or invalid")
	ErrConnect  = errors.New("could not connect to the SMTP relay")
	ErrTLS      = errors.New("could not establish verified TLS with the SMTP relay")
	ErrAuth     = errors.New("SMTP authentication is unavailable or rejected")
	ErrRejected = errors.New("SMTP relay did not confirm acceptance")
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
// address. VersionLab neither speaks SMTPUTF8 nor accepts caller-supplied headers.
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
		return ErrConnect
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
		return ErrConnect
	}
	defer client.Close()
	if settings.TLSMode == ModeSTARTTLS {
		supported, _ := client.Extension("STARTTLS")
		if !supported || client.StartTLS(tlsConfig) != nil {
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
		if settings.User == "" || settings.Secret == "" ||
			client.Auth(smtp.PlainAuth("", settings.User, settings.Secret, host)) != nil {
			return ErrAuth
		}
	}
	if err := client.Mail(settings.From); err != nil {
		return ErrRejected
	}
	if err := client.Rcpt(recipient); err != nil {
		return ErrRejected
	}
	writer, err := client.Data()
	if err != nil {
		return ErrRejected
	}
	if _, err := fmt.Fprintf(writer,
		"From: %s\r\nTo: %s\r\nSubject: VersionLab SMTP test\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=us-ascii\r\n\r\nThis test message was requested from VersionLab instance settings.\r\nNo action is required.\r\n",
		settings.From, recipient, time.Now().UTC().Format(time.RFC1123Z)); err != nil {
		return ErrRejected
	}
	if err := writer.Close(); err != nil {
		return ErrRejected
	}
	// DATA acceptance already completed; a failure to QUIT must not invite
	// retries that could result in duplicate mail.
	return nil
}
