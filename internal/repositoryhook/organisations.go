package repositoryhook

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

func endpointAAD(e Endpoint) []byte {
	if e.isSystem() {
		return []byte(e.ID + ":system:" + e.OwnerID)
	}
	if e.OrganisationID != "" {
		return []byte(e.ID + ":org:" + e.OrganisationID)
	}
	return []byte(e.ID + ":" + e.RepositoryID)
}

// OrganisationOwner checks current ownership and account suspension.
func OrganisationOwner(db *gorm.DB, org, actor string) (bool, error) {
	var count int64
	err := db.Table("memberships AS m").Joins("JOIN organisations o ON o.id=m.organisation_id").
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("m.organisation_id=? AND m.user_id=? AND m.role='owner'", org, actor).
		Count(&count).Error
	return count == 1, err
}

func organisationDeliveryAllowed(db *gorm.DB, e Endpoint, d Delivery) (bool, error) {
	if active, err := OrganisationOwner(db, e.OrganisationID, e.OwnerID); err != nil || !active {
		return false, err
	}
	if d.Event == Ping {
		return d.SourceRepositoryID == "", nil
	}
	if d.Event != ReleasePublished || d.SourceRepositoryID == "" {
		return false, nil
	}
	var count int64
	err := db.Table("repositories AS r").Joins("JOIN projects p ON p.id=r.project_id").
		Where("r.id=? AND r.archived=FALSE AND r.provisioning_state='active' AND p.organisation_id=?",
			d.SourceRepositoryID, e.OrganisationID).Count(&count).Error
	return count == 1, err
}

func (s *Service) CreateOrganisation(tx *gorm.DB, org, actor, rawURL, secret string) (Endpoint, error) {
	u, err := ValidateURL(rawURL)
	if err != nil {
		return Endpoint{}, err
	}
	if !ValidSecret(secret) {
		return Endpoint{}, errors.New("supply a webhook signing secret of 32–256 bytes")
	}
	return s.insertEndpoint(tx, Endpoint{OrganisationID: org, OwnerID: actor, URL: u,
		Events: []string{ReleasePublished}, Subscriptions: ReleasePublished}, secret)
}

func (s *Service) OrganisationEndpoints(ctx context.Context, org string) ([]Endpoint, error) {
	out := []Endpoint{}
	db := s.db.WithContext(ctx)
	if err := db.Where("organisation_id=?", org).Order("id").Find(&out).Error; err != nil {
		return nil, err
	}
	for i := range out {
		e := &out[i]
		e.Events = eventNames(e.Subscriptions)
		bound, err := OrganisationOwner(db, org, e.OwnerID)
		if err != nil {
			return nil, err
		}
		e.Paused = !bound
	}
	return out, nil
}

// EnqueueOrganisationRelease resolves membership from the repository's current
// project, inside the transaction that records the native-pinned release.
func (s *Service) EnqueueOrganisationRelease(tx *gorm.DB, payload Payload) error {
	if s == nil {
		return nil
	}
	if payload.Event != ReleasePublished {
		return ErrEndpoint
	}
	var org string
	if err := tx.Table("repositories AS r").Select("p.organisation_id").
		Joins("JOIN projects p ON p.id=r.project_id").
		Where("r.id=? AND r.archived=FALSE AND r.provisioning_state='active'", payload.RepositoryID).
		Scan(&org).Error; err != nil {
		return err
	}
	if org == "" {
		return nil
	}
	payload.OrganisationID = org
	return s.Enqueue(tx, payload, "")
}

// DeleteOrganisation removes all webhook endpoints and their queued payloads
// inside the transaction that deletes their organisation.
func DeleteOrganisation(tx *gorm.DB, org string) error {
	endpoints := tx.Model(&Endpoint{}).Select("id").Where("organisation_id=?", org)
	if err := tx.Where("endpoint_id IN (?)", endpoints).Delete(&Delivery{}).Error; err != nil {
		return err
	}
	return tx.Where("organisation_id=?", org).Delete(&Endpoint{}).Error
}
