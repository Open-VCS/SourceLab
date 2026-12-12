package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/loreserver"
	"github.com/Open-VCS/VersionLab/internal/store"
)

type controlledReadiness struct {
	lifecycle loreserver.State
	probe     func() error
}

func (p *controlledReadiness) Status() loreserver.Status {
	state := p.lifecycle
	return loreserver.Status{State: state, Ready: state == loreserver.StateReady, Version: "test"}
}

func (p *controlledReadiness) GRPCAddress() string         { return "127.0.0.1:41337" }
func (p *controlledReadiness) Ready(context.Context) error { return p.probe() }

func TestReadyRequiresServiceLifecycle(t *testing.T) {
	db, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, tc := range []struct {
		name           string
		before, during loreserver.State
		shutdown       bool
		probeErr       error
		wantCode       int
		wantMessage    string
	}{
		{name: "startup not complete", before: loreserver.StateStarting, wantCode: 503, wantMessage: "starting"},
		{name: "ready with successful probe", before: loreserver.StateReady, wantCode: 200, wantMessage: "version=test"},
		{name: "shutdown starts during probe", before: loreserver.StateReady, shutdown: true, wantCode: 503, wantMessage: "shutting down"},
		{name: "Lore exits during probe", before: loreserver.StateReady, during: loreserver.StateFailed, wantCode: 503, wantMessage: "failed"},
		{name: "child probe failure", before: loreserver.StateReady, probeErr: errors.New("test probe error"), wantCode: 503, wantMessage: "test probe error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			process := &controlledReadiness{lifecycle: tc.before}
			state := &serviceState{process: process}
			process.probe = func() error {
				if tc.shutdown {
					state.shuttingDown.Store(true)
				}
				if tc.during != "" {
					process.lifecycle = tc.during
				}
				return tc.probeErr
			}
			handler := routesWithState(lore.CLI{}, db, "", state)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ready", nil))
			if response.Code != tc.wantCode || !strings.Contains(response.Body.String(), tc.wantMessage) {
				t.Errorf("ready = %d %s; want %d containing %q", response.Code, response.Body, tc.wantCode, tc.wantMessage)
			}
			liveness := httptest.NewRecorder()
			handler.ServeHTTP(liveness, httptest.NewRequest(http.MethodGet, "/health", nil))
			if liveness.Code != http.StatusOK {
				t.Errorf("liveness = %d; want 200", liveness.Code)
			}
		})
	}
}

func TestHTTPShutdownAllowsHeaderTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	server := &http.Server{Handler: http.NotFoundHandler(), ReadHeaderTimeout: 5 * time.Second}
	defer server.Close()

	accepted := make(chan struct{}, 1)
	server.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			accepted <- struct{}{}
		}
	}
	go server.Serve(listener)
	conn, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// No request has arrived. Wait until the server is tracking the
	// connection before starting graceful shutdown.
	select {
	case <-accepted:
	case <-time.After(time.Second):
		t.Fatal("server did not accept connection")
	}
	if err := shutdownHTTP(server); err != nil {
		t.Fatalf("graceful shutdown with a pending header: %v", err)
	}
}
