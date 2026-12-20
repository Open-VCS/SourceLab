package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/internaltls"
	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/tlsroute"
)

const sharedLoreConnectionLimit = 128

type sharedLorePort struct {
	router *tlsroute.Router
	server *http.Server
	done   chan error
}

func startSharedLorePort(config *instanceconfig.LoreSharedPortConfig, manager *instanceconfig.Manager,
	child *loreserver.Config, service *loreauth.Service) (*sharedLorePort, error) {
	if config == nil {
		return nil, nil
	}
	ips, err := net.LookupIP(config.NativeHost)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("shared Lore port: native hostname %q must resolve to loopback inside SourceLab (configure Compose extra_hosts)", config.NativeHost)
	}
	dialable := false
	for _, ip := range ips {
		if !ip.IsLoopback() {
			return nil, fmt.Errorf("shared Lore port: native hostname %q must resolve only to loopback inside SourceLab (configure Compose extra_hosts)", config.NativeHost)
		}
		if ip.To4() != nil || child.BindHost == "[::]" {
			dialable = true
		}
	}
	if !dialable {
		return nil, fmt.Errorf("shared Lore port: map native hostname %q to 127.0.0.1 for an IPv4 Lore listener", config.NativeHost)
	}
	systemCA := lookupRuntimeSetting(manager, "security.system_ca_file", "/etc/ssl/certs/ca-certificates.crt", "SSL_CERT_FILE")
	authTLS, caPEM, err := internaltls.Manual(internaltls.Files{
		CertFile: config.CertFile, KeyFile: config.KeyFile, CAFile: systemCA,
	}, []string{config.AuthHost})
	if err != nil {
		return nil, fmt.Errorf("shared Lore port: validate public authentication TLS: %w", err)
	}
	authAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(config.AuthTCPPort)))
	authListener, err := net.Listen("tcp4", authAddress)
	if err != nil {
		return nil, fmt.Errorf("shared Lore port: bind private authentication HTTPS: %w", err)
	}

	address := net.JoinHostPort(strings.Trim(child.BindHost, "[]"), strconv.Itoa(int(config.PublicPort)))
	public, err := net.Listen("tcp", address)
	if err != nil {
		_ = authListener.Close()
		return nil, fmt.Errorf("shared Lore port: bind public TCP router: %w", err)
	}
	child.LoopbackGRPCPort = config.NativeTCPPort
	mux := http.NewServeMux()
	mountLoreAuth(mux, service)
	server := loreHTTPSAuthServer(authListener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if r.TLS == nil || !strings.EqualFold(r.TLS.ServerName, config.AuthHost) || !strings.EqualFold(host, config.AuthHost) {
			http.Error(w, "unexpected authentication hostname", http.StatusMisdirectedRequest)
			return
		}
		mux.ServeHTTP(w, r)
	}), authTLS)
	s := &sharedLorePort{
		router: tlsroute.Start(public, map[string]string{
			config.NativeHost: child.GRPCAddress(),
			config.AuthHost:   authListener.Addr().String(),
		}, sharedLoreConnectionLimit),
		server: server,
		done:   make(chan error, 1),
	}
	go func() {
		if err := server.ServeTLS(authListener, "", ""); !errors.Is(err, http.ErrServerClosed) {
			s.done <- err
		}
	}()
	probeAddress := strings.TrimPrefix(dialableBaseURL(public.Addr()), "http://")
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		s.Close()
		return nil, fmt.Errorf("shared Lore port: load authentication readiness trust anchor")
	}
	probeAuth := sharedAuthReadiness(probeAddress, config.AuthHost, roots)
	inner := child.ReadinessProbe
	child.ReadinessProbe = loreserver.ReadinessProbeFunc(func(ctx context.Context, target loreserver.ReadinessTarget) error {
		if err := probeAuth(ctx); err != nil {
			return fmt.Errorf("shared Lore port auth readiness: %w", err)
		}
		target.GRPCAddress = probeAddress
		return inner.Ready(ctx, target)
	})
	return s, nil
}

func sharedAuthReadiness(address, hostname string, roots *x509.CertPool) func(context.Context) error {
	protocols := new(http.Protocols)
	protocols.SetHTTP2(true)
	client := &http.Client{Transport: &http.Transport{
		Protocols:       protocols,
		TLSClientConfig: &tls.Config{ServerName: hostname, RootCAs: roots, MinVersion: tls.VersionTLS12},
	}}
	return func(ctx context.Context) error {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+address+"/epic_urc.UrcAuthApi/HealthCheck", bytes.NewReader(make([]byte, 5)))
		if err != nil {
			return err
		}
		request.Host = hostname
		request.Header.Set("Content-Type", "application/grpc")
		request.Header.Set("TE", "trailers")
		response, err := client.Do(request)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		payload, err := io.ReadAll(io.LimitReader(response.Body, 32))
		if err != nil {
			return err
		}
		expected := append([]byte{0, 0, 0, 0, 9, 10, 7}, "SERVING"...)
		if response.ProtoMajor != 2 || response.StatusCode != http.StatusOK ||
			response.Header.Get("Grpc-Status") != "" || response.Trailer.Get("Grpc-Status") != "0" ||
			!bytes.Equal(payload, expected) {
			return fmt.Errorf("expected a framed SERVING message and successful HTTP/2 gRPC trailer")
		}
		return nil
	}
}

func (s *sharedLorePort) Close() {
	_ = s.server.Close()
	s.router.Close()
}

func (s *sharedLorePort) Shutdown() {
	s.router.Drain()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.server.Shutdown(ctx)
}
