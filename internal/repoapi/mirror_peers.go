package repoapi

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/google/uuid"
)

const managedPrefix = "web-"

func deriveMirrorKey(key []byte) []byte {
	if len(key) == 0 {
		return nil
	}
	hash := sha256.New()
	hash.Write([]byte("sourcelab/repository-mirror-secret/v1\x00"))
	hash.Write(key)
	return hash.Sum(nil)
}

func (s *Server) mirrorCipher() (cipher.AEAD, error) {
	block, err := aes.NewCipher(s.mirrorKey)
	if err != nil {
		return nil, errors.New("mirror credential encryption unavailable")
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (s *Server) canManageMirrorPeers() bool {
	return s.mirrorWorkspace != "" && len(s.mirrorKey) != 0
}

func (s *Server) trustedLoreMirrorOrigins() []string {
	if s.configuration == nil {
		return nil
	}
	values, _ := s.configuration.Value(mirrorconfig.TrustedLoreOriginsKey).([]string)
	return values
}

func (s *Server) trustsPrivateGitOrigin(origin string) bool {
	if s.configuration == nil {
		return false
	}
	values, _ := s.configuration.Value(mirrorconfig.TrustedGitOriginsKey).([]string)
	return mirrorconfig.IsTrustedGitOrigin(origin, values)
}

func (s *Server) managedMirrorPeerAvailable(row mirrorconfig.ManagedPeer) bool {
	if !row.Restricted {
		return true
	}
	if row.Kind == "lore" {
		return mirrorconfig.IsTrustedLoreOrigin(row.AllowedOrigin, s.trustedLoreMirrorOrigins())
	}
	// This uses no DNS. A host whose addresses change is evaluated only by
	// the guarded connection; known private literals can be marked now.
	return s.validateGitMirrorHosts(fromManagedPeer(row)) == nil
}

func (s *Server) validateGitMirrorHosts(p mirrorconfig.Peer) error {
	for _, raw := range append([]string{p.URL}, p.LFSAllowedOrigins...) {
		u, err := url.Parse(raw)
		if err != nil {
			return mirrorbridge.ErrPublicMirror
		}
		if err := mirrorbridge.ValidateMirrorHTTPSHost(u.Hostname(), s.trustsPrivateGitOrigin("https://"+u.Host)); err != nil {
			return err
		}
	}
	return nil
}

func managedPeerView(row mirrorconfig.ManagedPeer) mirrorPeerView {
	return mirrorPeerView{ID: row.ID, Label: row.Label, Kind: row.Kind, Branch: row.Branch, Managed: true}
}

func fromManagedPeer(row mirrorconfig.ManagedPeer) mirrorconfig.Peer {
	p := mirrorconfig.Peer{ID: row.ID, RepositoryID: row.RepositoryID, Label: row.Label, Kind: row.Kind, URL: row.URL,
		AllowedOrigin: row.AllowedOrigin, Branch: row.Branch, NativeID: row.NativeID, Username: row.Username}
	_ = json.Unmarshal([]byte(row.LFSOrigins), &p.LFSAllowedOrigins)
	return p
}

func (s *Server) fetchManagedPeer(ctx context.Context, repo, id string) (mirrorconfig.ManagedPeer, error) {
	var row mirrorconfig.ManagedPeer
	err := s.orm.WithContext(ctx).Where("id=? AND repository_id=?", id, repo).Take(&row).Error
	return row, err
}

func (s *Server) createManagedMirrorPeer(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.requireMirrorPolicy(w, r, repo.ID) {
		return
	}

	if !s.canManageMirrorPeers() {
		fail(w, r, http.StatusServiceUnavailable, "browser-managed mirror destinations are unavailable")
		return
	}
	if repo.Archived {
		fail(w, r, http.StatusConflict, "unarchive the repository before adding a mirror destination")
		return
	}
	var in struct {
		Label      string   `json:"label"`
		Kind       string   `json:"kind"`
		URL        string   `json:"url"`
		Branch     string   `json:"branch"`
		NativeID   string   `json:"native_id"`
		Username   string   `json:"username"`
		Secret     string   `json:"secret"`
		LFSOrigins []string `json:"lfs_allowed_origins"`
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if !decodeMirrorBody(w, r, &in, 24576) {
		return
	}
	p := mirrorconfig.Peer{ID: managedPrefix + uuid.NewString(), RepositoryID: repo.ID, Label: strings.TrimSpace(in.Label),
		Kind: in.Kind, URL: strings.TrimSpace(in.URL), Branch: strings.TrimSpace(in.Branch), NativeID: strings.TrimSpace(in.NativeID), Username: in.Username, LFSAllowedOrigins: in.LFSOrigins}
	if err := mirrorconfig.ValidateManaged(&p, in.Secret); err != nil {
		fail(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if p.Kind == "git" {
		if err := s.validateGitMirrorHosts(p); err != nil {
			fail(w, r, http.StatusUnprocessableEntity, err.Error())
			return
		}
	} else if !mirrorconfig.IsTrustedLoreOrigin(p.AllowedOrigin, s.trustedLoreMirrorOrigins()) {
		fail(w, r, http.StatusUnprocessableEntity, "this Lore origin is not listed in Server settings → Mirroring → Trusted Lore mirror origins")
		return
	}
	aead, err := s.mirrorCipher()
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "mirror credential storage unavailable")
		return
	}
	var sealed []byte
	if in.Secret != "" {
		sealed = aead.Seal(nil, nil, []byte(in.Secret), []byte(repo.ID+"\x00"+p.ID))
	}
	origins, _ := json.Marshal(p.LFSAllowedOrigins)
	row := mirrorconfig.ManagedPeer{ID: p.ID, RepositoryID: repo.ID, Label: p.Label, Kind: p.Kind, URL: p.URL,
		AllowedOrigin: p.AllowedOrigin, Branch: p.Branch, NativeID: p.NativeID, Username: p.Username, LFSOrigins: string(origins), Ciphertext: sealed, Restricted: true}
	if err := s.auditMutation(r.Context(), actor, repo.ID, "add_mirror_peer", func(tx *Server) error {
		current, err := tx.findRepository(r.Context(), repo.ID)
		if err != nil {
			return err
		}
		if current == nil || current.Archived {
			return &apiError{http.StatusConflict, "unarchive the repository before adding a mirror destination"}
		}
		return tx.orm.Create(&row).Error
	}); err != nil {
		var api *apiError
		if errors.As(err, &api) {
			fail(w, r, api.status, api.message)
		} else {
			fail(w, r, http.StatusInternalServerError, "could not save mirror destination")
		}
		return
	}
	writeJSON(w, http.StatusCreated, managedPeerView(row))
}

func (s *Server) deleteManagedMirrorPeer(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.canManageMirrorPeers() {
		fail(w, r, http.StatusServiceUnavailable, "browser-managed mirror destinations are unavailable")
		return
	}
	id := r.PathValue("peer_id")
	if !strings.HasPrefix(id, managedPrefix) || !isUUID(strings.TrimPrefix(id, managedPrefix)) {
		fail(w, r, 404, "mirror destination not found")
		return
	}
	err := s.auditMutation(r.Context(), actor, repo.ID, "remove_mirror_peer", func(tx *Server) error {
		var n int64
		if err := tx.orm.Model(&mirrorjob.Job{}).Where("repository_id=? AND peer_ref=?", repo.ID, id).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return &apiError{http.StatusConflict, "remove this destination's mirror schedules first"}
		}
		r := tx.orm.Where("repository_id=? AND id=?", repo.ID, id).Delete(&mirrorconfig.ManagedPeer{})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return &apiError{http.StatusNotFound, "mirror destination not found"}
		}
		return nil
	})
	if err != nil {
		var api *apiError
		if errors.As(err, &api) {
			fail(w, r, api.status, api.message)
		} else {
			fail(w, r, 500, "could not remove mirror destination")
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) managedMirrorSecret(ctx context.Context, repo, id string) (string, error) {
	row, err := s.fetchManagedPeer(ctx, repo, id)
	if err != nil {
		return "", errors.New("mirror destination unavailable")
	}
	if len(row.Ciphertext) == 0 {
		return "", nil
	}
	aead, err := s.mirrorCipher()
	if err != nil {
		return "", err
	}
	raw, err := aead.Open(nil, nil, row.Ciphertext, []byte(repo+"\x00"+id))
	if err != nil {
		return "", errors.New("could not decrypt mirror credential")
	}
	return string(raw), nil
}

var blockedMirrorRanges = []netip.Prefix{
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("168.63.129.16/32"), netip.MustParsePrefix("100.100.100.200/32"),
	netip.MustParsePrefix("fd00:ec2::254/128"),
}

func allowedManagedMirrorIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, blocked := range blockedMirrorRanges {
		if blocked.Contains(ip) {
			return false
		}
	}
	return true
}

// Legacy destinations keep the existing administrator-managed network policy.
func checkLegacyManagedLiteral(p mirrorconfig.Peer) error {
	for _, raw := range append([]string{p.URL}, p.LFSAllowedOrigins...) {
		u, err := url.Parse(raw)
		if err != nil {
			return errors.New("invalid mirror host")
		}
		if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !allowedManagedMirrorIP(ip) {
			return errors.New("mirror cannot use loopback or system-service endpoints")
		}
		if host := strings.TrimRight(strings.ToLower(u.Hostname()), "."); host == "localhost" || strings.HasSuffix(host, ".localhost") {
			return errors.New("mirror cannot use loopback hosts")
		}
	}
	return nil
}
func checkLegacyManagedDNS(ctx context.Context, p mirrorconfig.Peer) error {
	return checkLegacyManagedDNSWithResolver(ctx, p, net.DefaultResolver.LookupNetIP)
}

func checkLegacyManagedDNSWithResolver(ctx context.Context, p mirrorconfig.Peer, resolve func(context.Context, string, string) ([]netip.Addr, error)) error {
	if err := checkLegacyManagedLiteral(p); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for i, raw := range append([]string{p.URL}, p.LFSAllowedOrigins...) {
		u, _ := url.Parse(raw)
		ips, err := resolve(ctx, "ip", u.Hostname())
		if err != nil || len(ips) == 0 {
			if p.Kind == "git" {
				if i > 0 {
					return mirrorbridge.ErrLFSDNS
				}
				return mirrorbridge.ErrGitDNS
			}
			return errors.New("managed mirror host could not be resolved")
		}
		for _, ip := range ips {
			if !allowedManagedMirrorIP(ip) {
				return errors.New("managed mirror host resolved to a blocked address")
			}
		}
	}
	return nil
}
