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
	if e.TeamID != "" {
		return []byte(e.ID + ":org:" + e.TeamID)
	}
	return []byte(e.ID + ":" + e.RepositoryID)
}

// TeamNamespaceOwner checks current ownership and account suspension.
func TeamNamespaceOwner(db *gorm.DB, org, actor string) (bool, error) {
	var count int64
	err := db.Table("memberships AS m").Joins("JOIN teams o ON o.id=m.team_id").
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("m.team_id=? AND m.user_id=? AND m.role='owner'", org, actor).
		Count(&count).Error
	return count == 1, err
}

func teamNamespaceDeliveryAllowed(db *gorm.DB, e Endpoint, d Delivery) (bool, error) {
	if active, err := TeamNamespaceOwner(db, e.TeamID, e.OwnerID); err != nil || !active {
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
		Where("r.id=? AND r.archived=FALSE AND r.provisioning_state='active' AND p.team_id=?",
			d.SourceRepositoryID, e.TeamID).Count(&count).Error
	return count == 1, err
}

func (s *Service) CreateTeamNamespace(tx *gorm.DB, org, actor, rawURL, secret string) (Endpoint, error) {
	u, err := ValidateURL(rawURL)
	if err != nil {
		return Endpoint{}, err
	}
	if !ValidSecret(secret) {
		return Endpoint{}, errors.New("supply a webhook signing secret of 32–256 bytes")
	}
	return s.insertEndpoint(tx, Endpoint{TeamID: org, OwnerID: actor, URL: u,
		Events: []string{ReleasePublished}, Subscriptions: ReleasePublished}, secret)
}

func (s *Service) TeamNamespaceEndpoints(ctx context.Context, org string) ([]Endpoint, error) {
	out := []Endpoint{}
	db := s.db.WithContext(ctx)
	if err := db.Where("team_id=?", org).Order("id").Find(&out).Error; err != nil {
		return nil, err
	}
	for i := range out {
		e := &out[i]
		e.Events = eventNames(e.Subscriptions)
		bound, err := TeamNamespaceOwner(db, org, e.OwnerID)
		if err != nil {
			return nil, err
		}
		e.Paused = !bound
	}
	return out, nil
}

// EnqueueTeamNamespaceRelease resolves membership from the repository's current
// project, inside the transaction that records the native-pinned release.
func (s *Service) EnqueueTeamNamespaceRelease(tx *gorm.DB, payload Payload) error {
	if s == nil {
		return nil
	}
	if payload.Event != ReleasePublished {
		return ErrEndpoint
	}
	var org string
	if err := tx.Table("repositories AS r").Select("p.team_id").
		Joins("JOIN projects p ON p.id=r.project_id").
		Where("r.id=? AND r.archived=FALSE AND r.provisioning_state='active'", payload.RepositoryID).
		Scan(&org).Error; err != nil {
		return err
	}
	if org == "" {
		return nil
	}
	payload.TeamID = org
	return s.Enqueue(tx, payload, "")
}

// DeleteTeamNamespace removes all webhook endpoints and their queued payloads
// inside the transaction that deletes their teamNamespace.
func DeleteTeamNamespace(tx *gorm.DB, org string) error {
	endpoints := tx.Model(&Endpoint{}).Select("id").Where("team_id=?", org)
	if err := tx.Where("endpoint_id IN (?)", endpoints).Delete(&Delivery{}).Error; err != nil {
		return err
	}
	return tx.Where("team_id=?", org).Delete(&Endpoint{}).Error
}
