package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/internaltls"
	"github.com/Open-VCS/SourceLab/internal/loreauth"
)

type internalAuthServer struct {
	env     []string
	done    chan error
	servers []*http.Server
	dir     string
}

func (s *internalAuthServer) Close() {
	for _, server := range s.servers {
		_ = server.Close()
	}
	_ = os.RemoveAll(s.dir)
}

func startInternalAuth(root string, endpoints loreEndpoints, service *loreauth.Service, managers ...*instanceconfig.Manager) (*internalAuthServer, error) {
	var manager *instanceconfig.Manager
	if len(managers) > 0 {
		manager = managers[0]
	}
	return startInternalAuthWithSharedPort(root, endpoints, service, manager, nil)
}

func startInternalAuthWithSharedPort(root string, endpoints loreEndpoints, service *loreauth.Service, manager *instanceconfig.Manager, shared *instanceconfig.LoreSharedPortConfig) (_ *internalAuthServer, err error) {
	mode := lookupRuntimeSetting(manager, "security.internal_tls_mode", "auto", "SOURCELAB_INTERNAL_TLS_MODE")
	if mode != "auto" && mode != "manual" {
		return nil, fmt.Errorf("SOURCELAB_INTERNAL_TLS_MODE must be auto or manual, got %q", mode)
	}
	var hosts, internalHosts []string
	ports := map[string]bool{}
	for _, raw := range []string{endpoints.Discovery, endpoints.JWKS, endpoints.Auth} {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" || strings.ContainsAny(u.Hostname(), " \t\r\n#") {
			return nil, fmt.Errorf("invalid Lore authentication URL %q", raw)
		}
		if u.Scheme == "http" && isLoopbackURL(raw) {
			continue // existing local HTTP development endpoints
		}
		if u.Scheme != "https" {
			return nil, fmt.Errorf("Lore authentication URL %q must use HTTPS outside loopback", raw)
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && !ip.Equal(net.IPv4(127, 0, 0, 1)) {
			return nil, fmt.Errorf("Lore authentication URL %q needs a hostname mapped to 127.0.0.1", raw)
		}
		if u.Hostname() != "127.0.0.1" {
			addresses, lookupErr := net.LookupIP(u.Hostname())
			if lookupErr != nil || !resolvesToInternalAuth(addresses) {
				return nil, fmt.Errorf("Lore authentication hostname %q must resolve to 127.0.0.1 inside the container; configure Compose extra_hosts (got %v, %v)", u.Hostname(), addresses, lookupErr)
			}
		}
		port := u.Port()
		if port == "" {
			port = "443"
		}
		hosts = append(hosts, u.Hostname())
		if shared != nil && port == fmt.Sprint(shared.PublicPort) {
			if !strings.EqualFold(u.Hostname(), shared.AuthHost) {
				return nil, fmt.Errorf("Lore authentication URL %q conflicts with the shared-port hostname", raw)
			}
			continue // the public TLS listener handles this hostname/port locally
		}
		internalHosts = append(internalHosts, u.Hostname())
		ports[port] = true
	}
	if len(hosts) == 0 && mode == "auto" {
		return nil, nil
	}
	var config *tls.Config
	var ca []byte
	if (shared == nil || len(internalHosts) > 0) && mode == "manual" {
		config, ca, err = internaltls.Manual(internaltls.Files{
			CertFile: lookupRuntimeSetting(manager, "security.internal_tls_cert_file", "", "SOURCELAB_INTERNAL_TLS_CERT_FILE"),
			KeyFile:  lookupRuntimeSetting(manager, "security.internal_tls_key_file", "", "SOURCELAB_INTERNAL_TLS_KEY_FILE"),
			CAFile:   lookupRuntimeSetting(manager, "security.internal_tls_ca_file", "", "SOURCELAB_INTERNAL_TLS_CA_FILE"),
		}, internalHosts)
	} else if len(internalHosts) > 0 {
		config, ca, err = internaltls.Prepare(filepath.Join(root, "internal-tls"), internalHosts)
	}
	if err != nil {
		return nil, fmt.Errorf("internal TLS (%s): %w", mode, err)
	}
	if len(hosts) == 0 {
		return nil, nil
	}
	dir, err := os.MkdirTemp("", "sourcelab-internal-auth-")
	if err != nil {
		return nil, err
	}
	s := &internalAuthServer{dir: dir, done: make(chan error, len(ports))}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	caPath := filepath.Join(dir, "ca.pem")
	systemCA, err := os.ReadFile(lookupRuntimeSetting(manager, "security.system_ca_file", "/etc/ssl/certs/ca-certificates.crt", "SSL_CERT_FILE"))
	if err != nil {
		return nil, fmt.Errorf("read system CA bundle for internal TLS: %w", err)
	}
	if err = os.WriteFile(caPath, append(append(systemCA, '\n'), ca...), 0600); err != nil {
		return nil, err
	}
	if shared != nil {
		hosts = append(hosts, shared.NativeHost)
	}
	noProxy := strings.Join(hosts, ",") + ",localhost,127.0.0.1,::1"
	for _, name := range []string{"NO_PROXY", "no_proxy"} {
		if value := os.Getenv(name); value != "" {
			noProxy += "," + value
		}
	}
	s.env = []string{"SSL_CERT_FILE=" + caPath, "NO_PROXY=" + noProxy, "no_proxy=" + noProxy}
	mux := http.NewServeMux()
	mountLoreAuth(mux, service)
	for port := range ports {
		listener, bindErr := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
		if bindErr != nil {
			return nil, fmt.Errorf("bind internal auth HTTPS on loopback (check port conflicts and unprivileged port policy): %w", bindErr)
		}
		server := loreHTTPSAuthServer(listener, mux, config)
		s.servers = append(s.servers, server)
		go func() { s.done <- server.ServeTLS(listener, "", "") }()
	}
	return s, nil
}

func loreHTTPSAuthServer(listener net.Listener, handler http.Handler, config *tls.Config) *http.Server {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetHTTP2(true)
	server := loreauth.NewHTTPServer(listener.Addr().String(), handler)
	server.Protocols = protocols
	server.TLSConfig = config
	return server
}

func resolvesToInternalAuth(addresses []net.IP) bool {
	hasIPv4 := false
	for _, ip := range addresses {
		switch {
		case ip.Equal(net.IPv4(127, 0, 0, 1)):
			hasIPv4 = true
		case ip.Equal(net.IPv6loopback):
			// localhost can also have an IPv6 entry. Clients fall back to IPv4.
		default:
			return false
		}
	}
	return hasIPv4
}
