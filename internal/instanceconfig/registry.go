package instanceconfig

import (
	"errors"
	"path/filepath"

	"github.com/Open-VCS/SourceLab/internal/ociregistry"
)

var registrySettings = []Setting{
	{Key: "registry.origin", Label: "OCI registry public origin", Description: "Public HTTPS origin of the independently hosted Distribution service. Empty disables registry authentication.", Default: "", Restart: true, DeploymentReason: "Configure TLS and a private registry listener before enabling it.", Env: []string{"SOURCELAB_REGISTRY_ORIGIN"}},
	{Key: "registry.signing_certificate_file", Label: "OCI token signing certificate", Description: "Absolute path to the dedicated PEM certificate trusted by Distribution.", Default: "", Restart: true, Sensitive: true, Env: []string{"SOURCELAB_REGISTRY_SIGNING_CERTIFICATE_FILE"}},
	{Key: "registry.signing_key_file", Label: "OCI token signing key file", Description: "Absolute path to the dedicated private P-256 key, readable by SourceLab only.", Default: "", Restart: true, Sensitive: true, Env: []string{"SOURCELAB_REGISTRY_SIGNING_KEY_FILE"}},
}

type RegistryConfig struct {
	Origin, CertificateFile, KeyFile string
}

func RegistryConfigFrom(values map[string]any) RegistryConfig {
	read := func(key string) string { value, _ := values["registry."+key].(string); return value }
	return RegistryConfig{Origin: read("origin"), CertificateFile: read("signing_certificate_file"), KeyFile: read("signing_key_file")}
}

func validateRegistrySettings(values map[string]any) error {
	cfg := RegistryConfigFrom(values)
	if cfg.Origin == "" && cfg.CertificateFile == "" && cfg.KeyFile == "" {
		return nil
	}
	if err := ociregistry.ValidateOrigin(cfg.Origin); err != nil {
		return err
	}
	forgeOrigin, _ := values["server.public_url"].(string)
	if err := ociregistry.ValidateOrigin(forgeOrigin); err != nil {
		return errors.New("registry authentication requires an HTTPS server.public_url without a path")
	}
	for _, path := range []string{cfg.CertificateFile, cfg.KeyFile} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return errors.New("registry requires absolute signing certificate and private key file paths")
		}
	}
	if cfg.CertificateFile == cfg.KeyFile {
		return errors.New("registry signing certificate and key must be in separate files")
	}
	return nil
}
