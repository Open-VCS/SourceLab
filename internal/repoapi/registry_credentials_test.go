package repoapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestRegistryCredentialManagementAndExchange(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	other, _ := insertActiveRepository(t, db, seed, "public")
	const origin = "https://registry.example.test:5443"
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := ociregistry.NewIssuer(orm, origin, der, key)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{RegistryIssuer: issuer})
	path := "/api/v1/repos/" + repo + "/registry-credentials"
	manifestPath := "/api/v1/repos/" + repo + "/registry-manifest?image=build%2Ftools&reference=latest"

	call := func(method, route, actor string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		reply := request(t, mux, method, route, actor, body)
		if reply.Code != want {
			t.Fatalf("%s %s: got %d, want %d", method, route, reply.Code, want)
		}
		return reply
	}
	call(http.MethodGet, manifestPath, "", nil, http.StatusUnauthorized)
	call(http.MethodGet, manifestPath, seed.OutsiderID, nil, http.StatusForbidden)
	invalid := strings.Replace(manifestPath, "build%2Ftools", "https%3A%2F%2Fnot-registry.example", 1)
	call(http.MethodGet, invalid, seed.OwnerID, nil, http.StatusUnprocessableEntity)
	body := ociregistry.NewCredential{Name: "Container build", Days: 7, Push: true}
	call(http.MethodGet, path, "", nil, http.StatusUnauthorized)
	call(http.MethodPost, path, seed.OutsiderID, body, http.StatusForbidden)
	call(http.MethodPost, path, seed.OwnerID, ociregistry.NewCredential{Name: "bad", Days: 31}, http.StatusUnprocessableEntity)
	created := call(http.MethodPost, path, seed.OwnerID, body, http.StatusCreated)
	credential := decode[ociregistry.IssuedCredential](t, created)
	if credential.ID == "" || !strings.HasPrefix(credential.Secret, "slreg_") || !credential.MayPush ||
		credential.ExpiresAt.Sub(credential.CreatedAt) != 7*24*time.Hour || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("incorrect credential metadata")
	}
	var digest string
	if err := db.QueryRow("SELECT digest FROM repository_registry_credentials WHERE id=?", credential.ID).Scan(&digest); err != nil ||
		len(digest) != 64 || strings.Contains(digest, credential.Secret) {
		t.Fatal("expected only the credential digest in storage")
	}
	list := call(http.MethodGet, path, seed.OwnerID, nil, http.StatusOK)
	if strings.Contains(list.Body.String(), credential.Secret) || strings.Contains(list.Body.String(), digest) ||
		!strings.Contains(list.Body.String(), "r/"+repo+"/") || !strings.Contains(list.Body.String(), origin) {
		t.Fatal("credential list failed to isolate secrets or provide registry coordinates")
	}
	call(http.MethodDelete, "/api/v1/repos/"+other+"/registry-credentials/"+credential.ID, seed.OwnerID, nil, http.StatusNotFound)
	exchange := issuer.Exchange(ociregistry.VerifyCredentialFromStore(orm))
	token := func(secret string, want int) {
		t.Helper()
		query := url.Values{"service": {origin}, "scope": {"repository:r/" + repo + "/test:pull,push"}}
		request := httptest.NewRequest(http.MethodGet, "/api/v1/registry/token?"+query.Encode(), nil)
		request.SetBasicAuth(credential.ID, secret)
		reply := httptest.NewRecorder()
		exchange.ServeHTTP(reply, request)
		if reply.Code != want || strings.Contains(reply.Body.String(), credential.Secret) {
			t.Fatalf("token exchange status %d, want %d", reply.Code, want)
		}
	}
	token("wrong", http.StatusUnauthorized)
	token(credential.Secret, http.StatusOK)
	call(http.MethodDelete, path+"/"+credential.ID, seed.OutsiderID, nil, http.StatusForbidden)
	call(http.MethodDelete, path+"/"+credential.ID, seed.OwnerID, nil, http.StatusNoContent)
	token(credential.Secret, http.StatusUnauthorized)
	call(http.MethodDelete, path+"/"+credential.ID, seed.OwnerID, nil, http.StatusNotFound)

	if _, err := db.Exec("UPDATE repositories SET archived=TRUE WHERE id=?", repo); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPost, path, seed.OwnerID, body, http.StatusConflict)
	body.Push = false
	call(http.MethodPost, path, seed.OwnerID, body, http.StatusCreated)
	var auditCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE repository_id = ? AND action IN ('create_registry_credential','revoke_registry_credential')", repo).Scan(&auditCount); err != nil || auditCount != 3 {
		t.Fatalf("unexpected credential audit history count %d: %v", auditCount, err)
	}
	off := http.NewServeMux()
	RegisterWithOptions(off, db, testUserID, nil, Options{})
	if got := request(t, off, http.MethodGet, path, seed.OwnerID, nil); got.Code != http.StatusNotFound {
		t.Fatalf("disabled registry exposes its credential route: %d", got.Code)
	}
}
