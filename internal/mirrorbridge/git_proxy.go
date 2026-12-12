package mirrorbridge

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// startGitMirrorProxy confines all connections by the stock Git HTTPS helper
// to a single origin. Unlike hostname pinning alone, this also covers any
// additional transport requests Git itself may initiate. It does not decrypt
// TLS, read Git credentials, or follow redirects. The per-process proxy is
// random-port, loopback-only and authenticated with an ephemeral credential.
func startGitMirrorProxy(ctx context.Context, origin string, dial func(context.Context, string, string) (net.Conn, error)) (string, func(), error) {
	_, _, err := net.SplitHostPort(origin)
	if err != nil {
		return "", nil, ErrPublicMirror
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return "", nil, ErrGitRemoteTransfer
	}
	ctx, cancel := context.WithCancel(ctx)
	username := "mirror"
	password := rand.Text()
	expectedAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
	handler := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "HTTPS tunnel required", http.StatusMethodNotAllowed)
			return
		}
		if subtle.ConstantTimeCompare([]byte(expectedAuth), []byte(r.Header.Get("Proxy-Authorization"))) != 1 {
			w.Header().Set("Proxy-Authenticate", `Basic realm="VersionLab mirror transport"`)
			http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
			return
		}
		// Compare precisely the CONNECT authority, including the port. The
		// validated configured origin, never a request header, feeds the dialer.
		if r.URL.Host == "" || !strings.EqualFold(r.URL.Host, origin) {
			http.Error(w, "destination is outside this Git mirror", http.StatusForbidden)
			return
		}
		upstream, err := dial(r.Context(), "tcp", origin)
		if err != nil {
			http.Error(w, "mirror origin unavailable", http.StatusBadGateway)
			return
		}
		defer upstream.Close()
		client, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer client.Close()
		stop := context.AfterFunc(ctx, func() {
			_ = client.Close()
			_ = upstream.Close()
		})
		defer stop()
		if _, err := buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		if err := buffered.Flush(); err != nil {
			return
		}
		done := make(chan struct{})
		go func() {
			_, err := io.Copy(upstream, buffered.Reader)
			if tcp, ok := upstream.(*net.TCPConn); ok && err == nil {
				_ = tcp.CloseWrite()
			} else {
				_ = upstream.Close()
			}
			close(done)
		}()
		_, _ = io.Copy(client, upstream)
		_ = client.Close()
		<-done
	}
	server := &http.Server{
		Handler:           http.HandlerFunc(handler),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       5 * time.Second,
		MaxHeaderBytes:    4 << 10,
	}
	go func() { _ = server.Serve(listener) }()
	stop := func() {
		cancel()
		_ = listener.Close()
		_ = server.Close()
	}
	proxyURL := (&url.URL{Scheme: "http", Host: listener.Addr().String(), User: url.UserPassword(username, password)}).String()
	return proxyURL, stop, nil
}
