package testfixture

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// SMTPRelay is an in-process disposable loopback relay for integration tests.
type SMTPRelay struct {
	Address  string
	CAFile   string
	Messages <-chan SMTPMessage
	Commands <-chan string
}

type SMTPMessage struct {
	From, To, Data string
}

type SMTPRelayOptions struct {
	Implicit, STARTTLS bool
	RejectAuth         bool
	// StartTLSReply overrides the TLS upgrade reply without negotiating TLS.
	StartTLSReply string
	// DataReply selects the reply after the complete SMTP DATA terminator.
	// An empty reply drops the connection instead of acknowledging it.
	DataReply func(SMTPMessage) string
	// BeforeData runs after the relay has accepted the envelope, before DATA.
	BeforeData func()
	// ServerName, when set, replaces the loopback IP SAN to exercise rejection.
	ServerName string
}

// StartSMTPRelay serves just the SMTP commands needed by SourceLab's transport,
// with real certificate verification and an optional TLS upgrade.
func StartSMTPRelay(t *testing.T, options SMTPRelayOptions) SMTPRelay {
	t.Helper()
	key, secret, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "SourceLab fixture relay"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		BasicConstraintsValid: true, IsCA: true,
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if options.ServerName != "" {
		cert.DNSNames = []string{options.ServerName}
	} else {
		cert.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, key, secret)
	if err != nil {
		t.Fatal(err)
	}
	ca := filepath.Join(t.TempDir(), "relay.crt")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	config := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: secret}}, MinVersion: tls.VersionTLS12}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	messages := make(chan SMTPMessage, 16)
	commands := make(chan string, 100)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveSMTPFixture(conn, config, options, messages, commands)
		}
	}()
	return SMTPRelay{Address: listener.Addr().String(), CAFile: ca, Messages: messages, Commands: commands}
}

func serveSMTPFixture(original net.Conn, config *tls.Config, options SMTPRelayOptions, messages chan<- SMTPMessage, commands chan<- string) {
	defer original.Close()
	_ = original.SetDeadline(time.Now().Add(15 * time.Second))
	conn := original
	secure := options.Implicit
	if secure {
		conn = tls.Server(conn, config)
	}
	reader := textproto.NewConn(conn)
	reply := func(line string) error { return reader.PrintfLine("%s", line) }
	if reply("220 sourcelab-fixture ESMTP") != nil {
		return
	}
	var message SMTPMessage
	for {
		line, err := reader.ReadLine()
		if err != nil {
			return
		}
		command, _, _ := strings.Cut(line, " ")
		select {
		case commands <- fmt.Sprintf("%t:%s", secure, command):
		default:
		}
		switch command {
		case "EHLO":
			if secure {
				err = reply("250-sourcelab-fixture\r\n250 AUTH PLAIN")
			} else if options.STARTTLS {
				err = reply("250-sourcelab-fixture\r\n250 STARTTLS")
			} else {
				err = reply("250-sourcelab-fixture\r\n250 AUTH PLAIN")
			}
		case "STARTTLS":
			if !options.STARTTLS || secure {
				return
			}
			if options.StartTLSReply != "" {
				err = reply(options.StartTLSReply)
				break
			}
			if reply("220 upgrade to TLS") != nil {
				return
			}
			conn = tls.Server(conn, config)
			reader = textproto.NewConn(conn)
			secure = true
		case "AUTH":
			if options.RejectAuth {
				err = reply("535 authentication rejected by fixture: private-server-reply")
			} else {
				err = reply("235 authenticated")
			}
		case "MAIL":
			message.From = line
			err = reply("250 sender OK")
		case "RCPT":
			message.To = line
			err = reply("250 recipient OK")
		case "DATA":
			if options.BeforeData != nil {
				options.BeforeData()
			}
			if reply("354 send message") != nil {
				return
			}
			body, err := io.ReadAll(io.LimitReader(reader.DotReader(), 64<<10))
			if err != nil {
				return
			}
			message.Data = string(body)
			select {
			case messages <- message:
			default:
			}
			response := "250 accepted"
			if options.DataReply != nil {
				response = options.DataReply(message)
			}
			if response == "" {
				return
			}
			err = reply(response)
			if err != nil {
				return
			}
		case "QUIT":
			_ = reply("221 bye")
			return
		default:
			err = reply("500 unexpected command")
		}
		if err != nil {
			return
		}
	}
}
