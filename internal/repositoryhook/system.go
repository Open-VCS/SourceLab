package repositoryhook

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSystemOwner = errors.New("system hook paused because its creator is no longer an active instance administrator")

// System hooks have no repository or organisation scope and always have a
// creator. Existing repository and organisation rows retain their old shape.
func (e Endpoint) isSystem() bool {
	return e.RepositoryID == "" && e.OrganisationID == "" && e.OwnerID != ""
}

func SystemEndpointScope(db *gorm.DB) *gorm.DB {
	return db.Where("repository_id='' AND organisation_id='' AND owner_id<>''")
}

func ActiveSystemHookOwner(db *gorm.DB, e Endpoint) (bool, error) {
	return activeInstanceAdmin(db, e.OwnerID)
}

func activeInstanceAdmin(db *gorm.DB, actor string) (bool, error) {
	var count int64
	err := db.Table("users").Where("id=? AND is_admin=TRUE AND suspended=FALSE", actor).Count(&count).Error
	return count == 1, err
}

func publicSystemHookSource(db *gorm.DB, repositoryID string) (bool, error) {
	var count int64
	err := db.Table("repositories").Where("id=? AND visibility='public' AND archived=FALSE AND provisioning_state='active'", repositoryID).Count(&count).Error
	return count == 1, err
}

func systemDeliveryAllowed(db *gorm.DB, e Endpoint, d Delivery) (bool, error) {
	if active, err := ActiveSystemHookOwner(db, e); err != nil || !active {
		return false, err
	}
	switch {
	case d.Event == Ping:
		return d.SourceRepositoryID == "", nil
	case d.Event == ReleasePublished && d.SourceRepositoryID != "":
		return publicSystemHookSource(db, d.SourceRepositoryID)
	default:
		return false, nil
	}
}

func (s *Service) CreateSystem(tx *gorm.DB, actor, rawURL, secret string) (Endpoint, error) {
	u, err := ValidateURL(rawURL)
	if err != nil {
		return Endpoint{}, err
	}
	if !ValidSecret(secret) {
		return Endpoint{}, errors.New("supply a webhook signing secret of 32–256 bytes")
	}
	if active, err := activeInstanceAdmin(tx, actor); err != nil {
		return Endpoint{}, err
	} else if !active {
		return Endpoint{}, ErrSystemOwner
	}
	return s.insertEndpoint(tx, Endpoint{OwnerID: actor, URL: u, Events: []string{ReleasePublished}, Subscriptions: ReleasePublished}, secret)
}

func (s *Service) SystemEndpoints(ctx context.Context) ([]Endpoint, error) {
	out := []Endpoint{}
	db := s.db.WithContext(ctx)
	if err := SystemEndpointScope(db).Order("id").Find(&out).Error; err != nil {
		return nil, err
	}
	for i := range out {
		e := &out[i]
		e.Events = eventNames(e.Subscriptions)
		active, err := ActiveSystemHookOwner(db, *e)
		if err != nil {
			return nil, err
		}
		e.Paused = !active
	}
	return out, nil
}

func (s *Service) EnqueueSystemPing(tx *gorm.DB, endpoint Endpoint) error {
	if !endpoint.isSystem() {
		return ErrEndpoint
	}
	return s.enqueueEndpoints(tx, Payload{Event: Ping}, []Endpoint{endpoint}, true)
}

// EnqueueSystemRelease sends only the minimal public release metadata, never
// titles, notes, user details, file content, or events from private repos.
func (s *Service) EnqueueSystemRelease(tx *gorm.DB, payload Payload) error {
	if s == nil {
		return nil
	}
	if payload.Event != ReleasePublished || payload.RepositoryID == "" || payload.Release == nil {
		return ErrEndpoint
	}
	allowed, err := publicSystemHookSource(tx, payload.RepositoryID)
	if err != nil || !allowed {
		return err
	}
	var endpoints []Endpoint
	if err := SystemEndpointScope(tx.Clauses(clause.Locking{Strength: "UPDATE"})).Order("id").Find(&endpoints).Error; err != nil {
		return err
	}
	return s.enqueueEndpoints(tx, Payload{
		Event: ReleasePublished, RepositoryID: payload.RepositoryID, RepositorySlug: payload.RepositorySlug, Release: payload.Release,
	}, endpoints, false)
}
