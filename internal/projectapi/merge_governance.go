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

const mergeGovernanceRoute = "/api/v1/teams/{team_id}/merge-governance"

type mergeGovernanceAPI struct {
	server *server
	db     *gorm.DB
	config *instanceconfig.Manager
}

type mergeGovernanceView struct {
	RequireMergeHeadRevision           bool `json:"require_merge_head_revision"`
	InstanceRequiresMergeHeadRevision  bool `json:"instance_requires_merge_head_revision"`
	EffectiveRequiresMergeHeadRevision bool `json:"effective_requires_merge_head_revision"`
	Minimum                            int  `json:"minimum_approvals"`
	Instance                           int  `json:"instance_minimum_approvals"`
	Effective                          int  `json:"effective_minimum_approvals"`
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
	org := r.PathValue("team_id")
	if !validUUID(org) {
		writeError(w, errNotFound("team"))
		return
	}
	db := a.db.WithContext(r.Context())
	if r.Method == http.MethodPut {
		var body struct {
			RequireMergeHeadRevision *bool `json:"require_merge_head_revision"`
			Minimum                  *int  `json:"minimum_approvals"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || (body.Minimum == nil && body.RequireMergeHeadRevision == nil) ||
			(body.Minimum != nil && (*body.Minimum < 0 || *body.Minimum > instanceconfig.MaxWebMergeApprovals)) {
			writeError(w, errInvalidOperation("supply a merge policy change; minimum approvals must be an integer between 0 and 20"))
			return
		}
		changed := false
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := teamcreation.LockTeamNamespace(tx, org); err != nil {
				return err
			}
			current, err := readTeamMergeGovernance(tx, org, actor)
			if err != nil {
				return err
			}
			updates := map[string]any{}
			if body.Minimum != nil && current.Minimum != *body.Minimum {
				updates["minimum_web_merge_approvals"] = *body.Minimum
			}
			if body.RequireMergeHeadRevision != nil && current.RequireMergeHeadRevision != *body.RequireMergeHeadRevision {
				updates["require_merge_head_revision"] = *body.RequireMergeHeadRevision
			}
			if len(updates) == 0 {
				return nil
			}
			if err := tx.Table("teams").Where("id=?", org).UpdateColumns(updates).Error; err != nil {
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
			log.Printf("sourcelab: team_audit action=change_merge_governance teamNamespace=%s actor=%s", org, actor)
		}
	}

	view, err := readTeamMergeGovernance(db, org, actor)
	if err != nil {
		writeGovernanceError(w, err)
		return
	}
	view.Instance = instanceconfig.MinimumWebMergeApprovals(a.config)
	view.Effective = max(view.Minimum, view.Instance)
	view.InstanceRequiresMergeHeadRevision = instanceconfig.RequireMergeHeadRevision(a.config)
	view.EffectiveRequiresMergeHeadRevision = view.InstanceRequiresMergeHeadRevision || view.RequireMergeHeadRevision
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, view)
}

func readTeamMergeGovernance(db *gorm.DB, org, actor string) (mergeGovernanceView, error) {
	var fields mergeGovernanceView
	found := db.Table("teams o").Select("o.minimum_web_merge_approvals AS minimum, o.require_merge_head_revision").
		Joins("JOIN memberships m ON m.team_id=o.id AND m.user_id=? AND m.role='owner'", actor).
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("o.id=?", org).Take(&fields)
	return fields, found.Error
}

func writeGovernanceError(w http.ResponseWriter, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, errPermissionDenied("only active team owners can manage merge governance"))
	} else {
		writeInternal(w, err)
	}
}
