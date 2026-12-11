package projectapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
)

const mergeGovernanceRoute = "/api/v1/organisations/{org_id}/merge-governance"

type mergeGovernanceAPI struct {
	server *server
	db     *gorm.DB
	config *instanceconfig.Manager
}

type mergeGovernanceView struct {
	Minimum   int `json:"minimum_approvals"`
	Instance  int `json:"instance_minimum_approvals"`
	Effective int `json:"effective_minimum_approvals"`
}

func (a mergeGovernanceAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+mergeGovernanceRoute, a.handle)
	mux.HandleFunc("PUT "+mergeGovernanceRoute, a.handle)
}

func (a mergeGovernanceAPI) handle(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.server.caller(w, r)
	if !ok {
		return
	}
	org := r.PathValue("org_id")
	if !validUUID(org) {
		writeError(w, errNotFound("organisation"))
		return
	}
	db := a.db.WithContext(r.Context())
	if r.Method == http.MethodPut {
		var body struct {
			Minimum *int `json:"minimum_approvals"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || body.Minimum == nil ||
			*body.Minimum < 0 || *body.Minimum > instanceconfig.MaxWebMergeApprovals {
			writeError(w, errInvalidOperation("minimum approvals must be an integer between 0 and 20"))
			return
		}
		changed := false
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := teamcreation.LockOrganisation(tx, org); err != nil {
				return err
			}
			current, err := readGovernanceMinimum(tx, org, actor)
			if err != nil || current == *body.Minimum {
				return err
			}
			if err := tx.Table("organisations").Where("id=?", org).UpdateColumn("minimum_web_merge_approvals", *body.Minimum).Error; err != nil {
				return err
			}
			changed = true
			return nil
		})
		if err != nil {
			writeGovernanceError(w, err)
			return
		}
		if changed {
			log.Printf("sourcelab: organisation_audit action=change_merge_governance organisation=%s actor=%s", org, actor)
		}
	}

	minimum, err := readGovernanceMinimum(db, org, actor)
	if err != nil {
		writeGovernanceError(w, err)
		return
	}
	instance := instanceconfig.MinimumWebMergeApprovals(a.config)
	writeJSON(w, http.StatusOK, mergeGovernanceView{Minimum: minimum, Instance: instance, Effective: max(minimum, instance)})
}

func readGovernanceMinimum(db *gorm.DB, org, actor string) (int, error) {
	var fields struct{ Minimum int }
	found := db.Table("organisations o").Select("o.minimum_web_merge_approvals AS minimum").
		Joins("JOIN memberships m ON m.organisation_id=o.id AND m.user_id=? AND m.role='owner'", actor).
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("o.id=?", org).Take(&fields)
	return fields.Minimum, found.Error
}

func writeGovernanceError(w http.ResponseWriter, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, errPermissionDenied("only active organisation owners can manage merge governance"))
	} else {
		writeInternal(w, err)
	}
}
