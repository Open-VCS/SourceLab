package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"database/sql"
	"errors"
	"net/http"
	"os"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/store"
)

const registryTokenPath = "/api/v1/registry/token"

func openRegistryIssuer(db *sql.DB, manager *instanceconfig.Manager) (*ociregistry.Issuer, error) {
	if manager == nil {
		return nil, nil
	}
	cfg := instanceconfig.RegistryConfigFrom(manager.Values())
	if cfg.Origin == "" {
		return nil, nil
	}
	info, err := os.Stat(cfg.KeyFile)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("registry signing key must be a readable regular file with no group or other permissions")
	}
	pair, err := tls.LoadX509KeyPair(cfg.CertificateFile, cfg.KeyFile)
	if err != nil {
		return nil, errors.New("cannot load registry signing certificate and private key")
	}
	key, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
	if !ok || len(pair.Certificate) != 1 {
		return nil, errors.New("registry signing identity requires a single P-256 certificate and matching key")
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		return nil, err
	}
	return ociregistry.NewIssuer(orm, cfg.Origin, pair.Certificate[0], key)
}

// This one route uses registry-specific credentials instead of browser
// cookies. Anonymous public pulls must still respect global browsing policy.
func registryTokenRealm(issuer *ociregistry.Issuer, db *sql.DB, manager *instanceconfig.Manager) (http.Handler, error) {
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		return nil, err
	}
	verify := ociregistry.VerifyCredentialFromStore(orm)
	exchange := issuer.Exchange(func(ctx context.Context, id, secret string) (ociregistry.Principal, error) {
		principal, err := verify(ctx, id, secret)
		if err != nil {
			return principal, err
		}
		if manager.ReadOnlyMode() {
			principal.MayPush = false
		}
		policy := manager.WebPolicy()
		if policy.Required {
			accepted, err := authapi.HasWebPolicyAcceptance(ctx, orm, principal.UserID, policy.Revision)
			if err != nil || !accepted {
				return ociregistry.Principal{}, ociregistry.ErrCredentialDenied
			}
		}
		return principal, nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("Authorization")) == 0 {
			settings, err := instance.Policy(r.Context(), orm, manager)
			w.Header().Set("Cache-Control", "no-store")
			if err != nil {
				http.Error(w, "registry authorization unavailable", http.StatusServiceUnavailable)
				return
			}
			if settings.RequireAuthentication || manager.WebPolicy().Required {
				w.Header().Set("WWW-Authenticate", `Basic realm="SourceLab registry"`)
				http.Error(w, "registry credential required", http.StatusUnauthorized)
				return
			}
		}
		exchange.ServeHTTP(w, r)
	}), nil
}
