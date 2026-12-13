// Package tlsroute routes TCP connections by the TLS ClientHello server name.
// The backend, not the router, terminates TLS.
package tlsroute

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	helloTimeout = 5 * time.Second
	helloLimit   = 128 << 10
)

type Router struct {
	listener net.Listener
	routes   map[string]string
	slots    chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	done     chan struct{}
	err      chan error
}

func Start(listener net.Listener, routes map[string]string, maxConnections int) *Router {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Router{listener: listener, routes: make(map[string]string, len(routes)), slots: make(chan struct{}, maxConnections),
		ctx: ctx, cancel: cancel, done: make(chan struct{}), err: make(chan error, 1)}
	for name, address := range routes {
		r.routes[strings.ToLower(name)] = address
	}
	go r.serve()
	return r
}

func (r *Router) Done() <-chan error { return r.err }

// Drain stops accepting without interrupting connections already routed.
func (r *Router) Drain() { _ = r.listener.Close() }

// Close force-closes any remaining connections and waits for their cleanup.
func (r *Router) Close() {
	r.cancel()
	r.Drain()
	<-r.done
}

func (r *Router) serve() {
	defer close(r.done)
	var active sync.WaitGroup
	defer active.Wait()
	var delay time.Duration
	for {
		conn, err := r.listener.Accept()
		if err != nil {
			// Match net/http's handling of transient accept errors, including
			// descriptor pressure. Do not spin or take down healthy routes.
			if temporary, ok := err.(net.Error); ok && temporary.Temporary() {
				delay = min(max(2*delay, 5*time.Millisecond), time.Second)
				timer := time.NewTimer(delay)
				select {
				case <-timer.C:
				case <-r.ctx.Done():
					timer.Stop()
					return
				}
				continue
			}
			if !errors.Is(err, net.ErrClosed) {
				r.err <- err
			}
			break
		}
		delay = 0
		select {
		case r.slots <- struct{}{}:
			active.Go(func() {
				defer func() { <-r.slots }()
				r.forward(conn)
			})
		default:
			_ = conn.Close()
		}
	}
}

var errHelloInspected = errors.New("TLS routing inspection complete")

type helloReader struct {
	net.Conn
	read io.Reader
}

func (c helloReader) Read(p []byte) (int, error) { return c.read.Read(p) }

// Inspection must not emit TLS records, even alerts. Only the destination
// server owns the wire protocol, and only after we select an allowed route.
func (c helloReader) Write([]byte) (int, error) { return 0, errHelloInspected }

func inspectHello(conn net.Conn) (string, *bytes.Buffer) {
	replay := new(bytes.Buffer)
	sniff := helloReader{Conn: conn, read: io.TeeReader(io.LimitReader(conn, helloLimit), replay)}
	var name string
	server := tls.Server(sniff, &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		name = strings.ToLower(hello.ServerName)
		return nil, errHelloInspected
	}})
	_ = server.Handshake()
	return name, replay
}

func (r *Router) forward(client net.Conn) {
	defer client.Close()
	stopClient := context.AfterFunc(r.ctx, func() { _ = client.Close() })
	defer stopClient()
	if err := client.SetReadDeadline(time.Now().Add(helloTimeout)); err != nil {
		return
	}
	name, replay := inspectHello(client)
	address, ok := r.routes[name]
	if !ok || name == "" {
		return
	}
	dialer := net.Dialer{Timeout: helloTimeout}
	backend, err := dialer.DialContext(r.ctx, "tcp", address)
	if err != nil {
		return
	}
	defer backend.Close()
	stopBackend := context.AfterFunc(r.ctx, func() { _ = backend.Close() })
	defer stopBackend()
	if err := client.SetReadDeadline(time.Time{}); err != nil {
		return
	}
	var pipe sync.WaitGroup
	pipe.Go(func() { relay(backend, io.MultiReader(replay, client)) })
	relay(client, backend)
	pipe.Wait()
}

func relay(dst net.Conn, src io.Reader) {
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return
	}
	if half, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = half.CloseWrite()
	} else {
		_ = dst.Close()
	}
}
