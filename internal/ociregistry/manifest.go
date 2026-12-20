package ociregistry

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/distribution/reference"
	"github.com/opencontainers/go-digest"
)

var (
	ErrManifestInput       = errors.New("invalid image name or manifest reference")
	ErrManifestAbsent      = errors.New("manifest not found")
	ErrManifestUnavailable = errors.New("registry manifest metadata unavailable")

	manifestMediaTypes = []string{
		"application/vnd.oci.image.manifest.v1+json",
		"application/vnd.oci.image.index.v1+json",
		"application/vnd.docker.distribution.manifest.v2+json",
		"application/vnd.docker.distribution.manifest.list.v2+json",
	}
	manifestClient = newManifestClient()
)

func newManifestClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.MaxResponseHeaderBytes = 32 << 10
	return &http.Client{
		Transport:     transport,
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type ManifestMetadata struct {
	Digest    string `json:"digest"`
	MediaType string `json:"media_type"`
	Size      *int64 `json:"size"`
}

// InspectManifest reads only manifest headers at the configured registry
// origin. It scopes the credential to one exact image in the requested
// repository and never returns the token, upstream headers, or body.
func (i *Issuer) InspectManifest(ctx context.Context, actor, repository, image, ref string) (ManifestMetadata, error) {
	return i.inspectManifest(ctx, manifestClient, actor, repository, image, ref)
}

func (i *Issuer) inspectManifest(ctx context.Context, client *http.Client, actor, repository, image, ref string) (ManifestMetadata, error) {
	name := "r/" + repository + "/" + image
	id, ok := RepositoryID(name)
	if !ok || id != repository || image == "" || len(ref) > 140 {
		return ManifestMetadata{}, ErrManifestInput
	}
	requestedDigest, digestErr := digest.Parse(ref)
	if digestErr != nil {
		named, err := reference.WithName(name)
		if err != nil {
			return ManifestMetadata{}, ErrManifestInput
		}
		if _, err := reference.WithTag(named, ref); err != nil {
			return ManifestMetadata{}, ErrManifestInput
		}
	}
	principal := Principal{UserID: actor, RepositoryID: repository}
	perms, err := allowedRepository(ctx, i.db, principal, repository)
	if err != nil || actor == "" || !perms.pull {
		return ManifestMetadata{}, ErrCredentialDenied
	}
	token, err := i.issue(ctx, principal, []string{"repository:" + name + ":pull"}, time.Now())
	if err != nil {
		return ManifestMetadata{}, ErrManifestUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, i.Origin()+"/v2/"+name+"/manifests/"+ref, nil)
	if err != nil {
		return ManifestMetadata{}, ErrManifestUnavailable
	}
	request.Header.Set("Accept", strings.Join(manifestMediaTypes, ", "))
	request.Header.Set("Authorization", "Bearer "+token.Token)
	response, err := client.Do(request)
	if err != nil {
		return ManifestMetadata{}, ErrManifestUnavailable
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotFound:
		return ManifestMetadata{}, ErrManifestAbsent
	case http.StatusOK:
	default:
		return ManifestMetadata{}, ErrManifestUnavailable
	}
	reported, err := digest.Parse(response.Header.Get("Docker-Content-Digest"))
	if err != nil || (digestErr == nil && reported != requestedDigest) {
		return ManifestMetadata{}, ErrManifestUnavailable
	}
	typ, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil {
		return ManifestMetadata{}, ErrManifestUnavailable
	}
	for _, supported := range manifestMediaTypes {
		if typ == supported {
			var size *int64
			if response.ContentLength >= 0 {
				size = &response.ContentLength
			}
			return ManifestMetadata{Digest: reported.String(), MediaType: typ, Size: size}, nil
		}
	}
	return ManifestMetadata{}, ErrManifestUnavailable
}
