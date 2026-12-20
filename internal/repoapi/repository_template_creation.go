package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gorm.io/gorm"
)

type repositoryTemplatePin struct {
	RepositoryID string `json:"repository_id"`
	NativeID     string `json:"native_id"`
	Generation   string `json:"generation"`
	Branch       string `json:"branch"`
	Revision     string `json:"revision"`
}

func (p repositoryTemplatePin) valid() bool {
	return isUUID(p.RepositoryID) && isUUID(p.Generation) && validLoreRepositoryID(p.NativeID) &&
		fullMergeHash(p.Branch, 32) && p.Branch == strings.ToLower(p.Branch) &&
		fullMergeHash(p.Revision, 64) && p.Revision == strings.ToLower(p.Revision)
}

type repositoryTemplateBinding struct {
	repositoryTemplatePin
	Version int    `json:"version"`
	Digest  string `json:"digest"`
}

func encodeRepositoryTemplateBinding(pin *repositoryTemplatePin, files []repositoryInitialFile) (*string, error) {
	if pin == nil {
		return nil, nil
	}
	digest := fingerprintInitialFiles(files)
	if !pin.valid() || digest == nil {
		return nil, &apiError{http.StatusUnprocessableEntity, "choose an exact non-empty repository template revision"}
	}
	raw, err := json.Marshal(repositoryTemplateBinding{repositoryTemplatePin: *pin, Version: 1, Digest: *digest})
	if err != nil {
		return nil, err
	}
	value := string(raw)
	return &value, nil
}

func decodeRepositoryTemplateBinding(raw string) (repositoryTemplateBinding, error) {
	var binding repositoryTemplateBinding
	if json.Unmarshal([]byte(raw), &binding) != nil || binding.Version != 1 || !binding.valid() || !fullMergeHash(binding.Digest, 64) {
		return repositoryTemplateBinding{}, errTemplateSharingChanged
	}
	return binding, nil
}

// A new explicit selection can recover an expired receipt after the source
// has been shared again, but only the exact original pin and bytes. The
// caller validates current consent and must atomically replace the old lease.
func sameTemplateContentFromRenewedConsent(prior, next string) bool {
	oldBinding, oldErr := decodeRepositoryTemplateBinding(prior)
	newBinding, newErr := decodeRepositoryTemplateBinding(next)
	if oldErr != nil || newErr != nil || oldBinding.Generation == newBinding.Generation {
		return false
	}
	oldBinding.Generation = newBinding.Generation
	return oldBinding == newBinding
}

func (s *Server) checkRepositoryTemplateBinding(ctx context.Context, db *gorm.DB, data *string, actor string, lock bool) error {
	if data == nil {
		return nil
	}
	binding, err := decodeRepositoryTemplateBinding(*data)
	if err != nil {
		return err
	}
	_, err = s.requireSharedRepositoryTemplate(ctx, db, binding.RepositoryID, binding.NativeID, binding.Generation, actor, lock)
	return err
}

func (s *Server) prepareRepositoryTemplate(ctx context.Context, pin repositoryTemplatePin, actor string) ([]repositoryInitialFile, error) {
	source, err := s.requireSharedRepositoryTemplate(ctx, s.orm, pin.RepositoryID, pin.NativeID, pin.Generation, actor, false)
	if err != nil {
		return nil, err
	}
	files, err := s.loadRepositoryTemplatePin(ctx, source, actor, pin.Branch, pin.Revision)
	switch {
	case errors.Is(err, errBranchSnapshotSize):
		return nil, &apiError{http.StatusRequestEntityTooLarge, "this template revision exceeds the permitted source size or file count"}
	case errors.Is(err, errBranchSnapshotTree):
		return nil, &apiError{http.StatusConflict, "this template revision does not contain a supported verified file tree"}
	case errors.Is(err, errSnapshotDisk):
		return nil, &apiError{http.StatusInsufficientStorage, "not enough free space for template preparation"}
	case err != nil:
		return nil, &apiError{http.StatusServiceUnavailable, "could not prepare the shared Lore template; retry shortly"}
	default:
		return files, nil
	}
}
