package instanceconfig

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

const (
	LoreSharedPortEnabledKey = "lore.shared_port_enabled"
	loreSharedGRPCPortKey    = "lore.shared_port_grpc_port"
	loreSharedAuthPortKey    = "lore.shared_port_auth_port"
	loreSharedAuthCertKey    = "security.lore_shared_auth_cert_file"
	loreSharedAuthKeyKey     = "security.lore_shared_auth_key_file"
)

var sharedLorePortSettings = []Setting{
	{Key: LoreSharedPortEnabledKey, Label: "Share Lore and authentication TCP port",
		Description: "Route TLS by hostname on the native TCP port. Native QUIC stays on UDP. Requires distinct native and authentication hostnames and certificates.",
		Default:     false, Restart: true, Env: []string{"SOURCELAB_LORE_SHARED_PORT_ENABLED"},
		DeploymentReason: "Publish the native TCP and UDP port directly and provision the certificates and internal hostname mapping before enabling."},
	{Key: loreSharedGRPCPortKey, Label: "Shared-port internal Lore TCP port",
		Description: "Loopback TCP port for the official Lore server when port sharing is enabled. Never publish this port.",
		Default:     int64(41338), Restart: true, Env: []string{"SOURCELAB_LORE_SHARED_PORT_GRPC_PORT"}, Validate: integerRange(1024, 65535),
		DeploymentReason: "The router and native server must bind different TCP ports."},
	{Key: loreSharedAuthPortKey, Label: "Shared-port internal authentication TCP port",
		Description: "Local HTTPS backend for the shared-port router. Zero lets the OS allocate a loopback port. Never publish this port.",
		Default:     int64(0), Restart: true, Env: []string{"SOURCELAB_LORE_SHARED_PORT_AUTH_PORT"}, Validate: integerRange(0, 65535),
		DeploymentReason: "The authentication listener is confined to loopback; configure this only for a deployment that needs a fixed internal port."},
	{Key: loreSharedAuthCertKey, Label: "Shared-port authentication certificate chain",
		Description: "Mounted PEM containing the HTTPS authentication hostname's certificate and intermediates.",
		Default:     "", Restart: true, Env: []string{"SOURCELAB_LORE_SHARED_AUTH_CERT_FILE"},
		DeploymentReason: "The client must trust the chain. The generated loopback CA is not a substitute for this public certificate."},
	{Key: loreSharedAuthKeyKey, Label: "Shared-port authentication private key", Description: "Mounted private key matching the authentication certificate.",
		Default: "", Sensitive: true, Restart: true, Env: []string{"SOURCELAB_LORE_SHARED_AUTH_KEY_FILE"}},
}

type LoreSharedPortConfig struct {
	NativeHost, AuthHost, CertFile, KeyFile string
	PublicPort, NativeTCPPort, AuthTCPPort  uint16
}

// LoreSharedPort resolves validated on-disk/env settings; it never opens a
// listener or mutates deployment settings.
func LoreSharedPort(values map[string]any) (*LoreSharedPortConfig, error) {
	if values[LoreSharedPortEnabledKey] != true {
		return nil, nil
	}
	str := func(key string) string { v, _ := values[key].(string); return strings.TrimSpace(v) }
	port := func(key string) uint16 { v, _ := values[key].(int64); return uint16(v) }
	shared := &LoreSharedPortConfig{
		PublicPort: port("lore.port"), NativeTCPPort: port(loreSharedGRPCPortKey), AuthTCPPort: port(loreSharedAuthPortKey),
		CertFile: str(loreSharedAuthCertKey), KeyFile: str(loreSharedAuthKeyKey),
	}
	origin := func(key, scheme string) (string, error) {
		parsed, err := url.Parse(str(key))
		if err == nil && parsed.Scheme == scheme && parsed.User == nil && parsed.RawQuery == "" && !parsed.ForceQuery &&
			parsed.Fragment == "" && (parsed.Path == "" || parsed.Path == "/") &&
			parsed.Port() == strconv.Itoa(int(shared.PublicPort)) {
			host := strings.ToLower(parsed.Hostname())
			if dnsHost.MatchString(host) && net.ParseIP(host) == nil && !strings.HasSuffix(host, ".") {
				return host, nil
			}
		}
		return "", fmt.Errorf("shared Lore port requires %s to be a %s:// DNS origin with explicit port %d", key, scheme, shared.PublicPort)
	}
	var err error
	if shared.NativeHost, err = origin("lore.public_url", "lores"); err != nil {
		return nil, err
	}
	if shared.AuthHost, err = origin("authentication.lore_auth_url", "https"); err != nil {
		return nil, err
	}
	if shared.AuthHost == shared.NativeHost {
		return nil, fmt.Errorf("shared Lore port requires different native Lore and authentication hostnames")
	}
	web, err := url.Parse(str("server.public_url"))
	if err != nil || web.Scheme != "https" || web.Hostname() == "" || web.User != nil ||
		(strings.EqualFold(web.Hostname(), shared.AuthHost) && web.Port() == strconv.Itoa(int(shared.PublicPort))) {
		return nil, fmt.Errorf("shared Lore port requires a separate HTTPS server.public_url for browser approval")
	}
	switch str("lore.bind_host") {
	case "127.0.0.1", "0.0.0.0", "[::]":
	default:
		return nil, fmt.Errorf("shared Lore port requires lore.bind_host to accept IPv4 loopback callbacks")
	}
	if values["security.lore_tls_insecure"] == true {
		return nil, fmt.Errorf("shared Lore port requires verified native Lore TLS")
	}
	if shared.PublicPort < 1024 || shared.NativeTCPPort < 1024 || (shared.AuthTCPPort > 0 && shared.AuthTCPPort < 1024) {
		return nil, fmt.Errorf("shared Lore listeners require unprivileged ports (1024 or higher)")
	}
	used := map[uint16]bool{}
	for _, p := range []uint16{shared.PublicPort, shared.NativeTCPPort, shared.AuthTCPPort, port("lore.health_port")} {
		if p != 0 && used[p] {
			return nil, fmt.Errorf("shared Lore port conflicts with another Lore listener on port %d", p)
		}
		used[p] = true
	}
	if shared.CertFile == "" || shared.KeyFile == "" {
		return nil, fmt.Errorf("shared Lore port requires an authentication certificate and private key")
	}
	return shared, nil
}
