package tlsroute

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/internaltls"
)

func TestTLSRoutesPreserveHandshakeAndApplicationData(t *testing.T) {
	const native, auth = "native.example.test", "auth.example.test"
	cfg, ca, err := internaltls.Prepare(t.TempDir(), []string{native, auth})
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		t.Fatal("invalid test CA")
	}
	public := loopback(t)
	nativeBackend := tlsEcho(t, cfg, "Lore: ")
	authBackend := tlsEcho(t, cfg, "HTTPS: ")
	r := Start(public, map[string]string{native: nativeBackend, auth: authBackend}, 32)
	t.Cleanup(r.Close)
	client := func(name string, fragment bool) (*tls.Conn, error) {
		c, err := net.DialTimeout("tcp", public.Addr().String(), time.Second)
		if err != nil {
			return nil, err
		}
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		if fragment {
			c = &fragmentClientHello{Conn: c}
		}
		tlsConn := tls.Client(c, &tls.Config{RootCAs: roots, ServerName: name, MinVersion: tls.VersionTLS12})
		if err := tlsConn.Handshake(); err != nil {
			_ = tlsConn.Close()
			return nil, err
		}
		return tlsConn, nil
	}
	for _, tc := range []struct{ name, answer string }{{native, "Lore: test"}, {auth, "HTTPS: test"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, err := client(tc.name, true)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			checkEcho(t, c, tc.answer)
		})
	}
	t.Run("rejected", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"unknown.example.test", "127.0.0.1"} {
			if c, err := client(name, false); err == nil {
				_ = c.Close()
				t.Fatalf("unexpected TLS connection for %s", name)
			}
		}
		c, err := net.DialTimeout("tcp", public.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(time.Second))
		_, _ = io.WriteString(c, "not TLS")
		var got [1]byte
		if n, err := c.Read(got[:]); n != 0 || err == nil {
			t.Fatalf("non-TLS connection was not rejected: %d, %v", n, err)
		}
	})
	t.Run("drain", func(t *testing.T) {
		// A distinct listener keeps the parallel routing cases independent.
		listener := loopback(t)
		router := Start(listener, map[string]string{native: nativeBackend}, 1)
		defer router.Close()
		c, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", listener.Addr().String(),
			&tls.Config{RootCAs: roots, ServerName: native, MinVersion: tls.VersionTLS12})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(time.Second))
		if overflow, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", listener.Addr().String(),
			&tls.Config{RootCAs: roots, ServerName: native, MinVersion: tls.VersionTLS12}); err == nil {
			_ = overflow.Close()
			t.Fatal("connection cap not enforced")
		}
		router.Drain()
		if late, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second); err == nil {
			_ = late.Close()
			t.Fatal("accepted a new connection after drain")
		}
		checkEcho(t, c, "Lore: test")
		router.Close()
		if _, err := c.Read(make([]byte, 1)); err == nil {
			t.Fatal("router retained a connection after forced shutdown")
		}
	})
}

func checkEcho(t *testing.T, c net.Conn, want string) {
	t.Helper()
	if _, err := io.WriteString(c, "test"); err != nil {
		t.Fatal(err)
	}
	response := make([]byte, len(want))
	if _, err := io.ReadFull(c, response); err != nil || string(response) != want {
		t.Fatalf("got %q (%v), want %q", response, err, want)
	}
}

func loopback(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func tlsEcho(t *testing.T, cfg *tls.Config, prefix string) string {
	t.Helper()
	l := tls.NewListener(loopback(t), cfg)
	done := make(chan struct{})
	go func() {
		var active sync.WaitGroup
		defer func() { active.Wait(); close(done) }()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			active.Go(func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(2 * time.Second))
				buf := make([]byte, 4)
				if _, err := io.ReadFull(c, buf); err == nil {
					_, _ = c.Write(append([]byte(prefix), buf...))
				}
				_, _ = io.Copy(io.Discard, c)
			})
		}
	}()
	t.Cleanup(func() { _ = l.Close(); <-done })
	return l.Addr().String()
}

type fragmentClientHello struct {
	net.Conn
	sent bool
}

func (c *fragmentClientHello) Write(data []byte) (int, error) {
	if c.sent || len(data) < 16 || data[0] != 22 {
		return c.Conn.Write(data)
	}
	c.sent = true
	const split = 11
	length := int(binary.BigEndian.Uint16(data[3:5]))
	if length <= split || length+5 > len(data) {
		return c.Conn.Write(data)
	}
	var wire bytes.Buffer
	for _, part := range [][]byte{data[5 : 5+split], data[5+split : 5+length]} {
		var header [5]byte
		copy(header[:], data[:5])
		binary.BigEndian.PutUint16(header[3:], uint16(len(part)))
		wire.Write(header[:])
		wire.Write(part)
	}
	wire.Write(data[5+length:])
	// Separately fragment the TCP writes, including the TLS record header.
	for wire.Len() > 0 {
		if _, err := c.Conn.Write(wire.Next(3)); err != nil {
			return 0, err
		}
	}
	return len(data), nil
}
