package instanceconfig

import (
	"errors"
	"net/url"
	"strings"
)

func webOIDCSettings() []Setting {
	return []Setting{
		{Key: "authentication.web_oidc_enabled", Label: "External web sign-in", Description: "Allow sign-in to linked VersionLab accounts through the configured external OIDC provider. Does not change native Lore authentication or local password sign-in.", Default: false, Env: []string{"VERSIONLAB_WEB_OIDC_ENABLED"}, Editable: true},
		{Key: "authentication.web_oidc_issuer", Label: "External web OIDC issuer", Description: "Exact discovery issuer URL of an operator-trusted OIDC provider. All discovered endpoints must use the same HTTPS origin.", Constraints: "An HTTPS issuer URL, or empty when disabled.", Default: "", Env: []string{"VERSIONLAB_WEB_OIDC_ISSUER"}, Restart: true, DeploymentReason: "The issuer and client identifier jointly define the trust boundary for external accounts.", Validate: validateWebIssuer},
		{Key: "authentication.web_oidc_client_id", Label: "External web OIDC client ID", Description: "Client identifier for the confidential, authorization-code application configured at the external issuer.", Default: "", Env: []string{"VERSIONLAB_WEB_OIDC_CLIENT_ID"}, Restart: true, DeploymentReason: "Configure the external client and exact callback URL together.", Validate: validateWebClientID},
		{Key: "authentication.web_oidc_client_secret", Label: "External web OIDC client secret", Description: "Secret for the external web OIDC client. Prefer the read-only mounted secret file.", Default: "", Env: []string{"VERSIONLAB_WEB_OIDC_CLIENT_SECRET"}, Sensitive: true, Restart: true, SecretFileKey: "authentication.web_oidc_client_secret_file", Validate: validateWebClientSecret},
		{Key: "authentication.web_oidc_client_secret_file", Label: "External web OIDC client secret file", Description: "Optional read-only file supplying the external OIDC client secret.", Default: "", Env: []string{"VERSIONLAB_WEB_OIDC_CLIENT_SECRET_FILE"}, Sensitive: true, Restart: true},
	}
}

func validateWebIssuer(v any) error {
	raw := v.(string)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || strings.TrimSpace(raw) != raw || u.Scheme != "https" || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || u.Opaque != "" {
		return errors.New("must be an HTTPS issuer URL without user information, query or fragment")
	}
	return nil
}

func validateWebClientID(v any) error {
	value := v.(string)
	if len(value) > 256 || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\x00\r\n") {
		return errors.New("must be a valid client identifier of at most 256 bytes")
	}
	return nil
}

func validateWebClientSecret(v any) error {
	value := v.(string)
	if len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n") {
		return errors.New("must be a client secret of at most 4096 bytes without line breaks")
	}
	return nil
}

func validateWebOIDC(values map[string]any) error {
	if enabled, _ := values["authentication.web_oidc_enabled"].(bool); !enabled {
		return nil
	}
	str := func(k string) string { v, _ := values[k].(string); return v }
	if str("authentication.web_oidc_issuer") == "" || str("authentication.web_oidc_client_id") == "" ||
		str("authentication.web_oidc_client_secret") == "" {
		return errors.New("external web OIDC requires an issuer, client ID and client secret")
	}
	web, err := url.Parse(str("server.public_url"))
	if err != nil || web.Scheme != "https" || web.Hostname() == "" || web.User != nil ||
		web.RawQuery != "" || web.ForceQuery || web.Fragment != "" || web.Path != "" && web.Path != "/" {
		return errors.New("external web OIDC requires an HTTPS public URL at the origin root")
	}
	return nil
}
