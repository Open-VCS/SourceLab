package projectapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/pullcommits"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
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
	RequireRefreshedSourceApproval           bool     `json:"require_refreshed_source_approval"`
	InstanceRequiresRefreshedSourceApproval  bool     `json:"instance_requires_refreshed_source_approval" gorm:"-"`
	EffectiveRequiresRefreshedSourceApproval bool     `json:"effective_requires_refreshed_source_approval" gorm:"-"`
	RequireCodeOwnerApproval                 bool     `json:"require_code_owner_approval"`
	InstanceRequiresCodeOwnerApproval        bool     `json:"instance_requires_code_owner_approval"`
	EffectiveRequiresCodeOwnerApproval       bool     `json:"effective_requires_code_owner_approval"`
	PullMaxCommits                           int64    `json:"pull_max_commits"`
	InstancePullMaxCommits                   int64    `json:"instance_pull_max_commits" gorm:"-"`
	EffectivePullMaxCommits                  int64    `json:"effective_pull_max_commits" gorm:"-"`
	RetainMergeSourceBranch                  bool     `json:"retain_merge_source_branch"`
	InstanceRetainsMergeSourceBranch         bool     `json:"instance_retains_merge_source_branch" gorm:"-"`
	EffectiveRetainsMergeSourceBranch        bool     `json:"effective_retains_merge_source_branch" gorm:"-"`
	RequireResolvedMergeThreads              bool     `json:"require_resolved_merge_threads"`
	InstanceRequiresResolvedMergeThreads     bool     `json:"instance_requires_resolved_merge_threads"`
	EffectiveRequiresResolvedMergeThreads    bool     `json:"effective_requires_resolved_merge_threads"`
	RequiredCheckContexts                    []string `json:"required_check_contexts" gorm:"-"`
	InstanceRequiredCheckContexts            []string `json:"instance_required_check_contexts" gorm:"-"`
	EffectiveRequiredCheckContexts           []string `json:"effective_required_check_contexts" gorm:"-"`
	RequireMergeHeadRevision                 bool     `json:"require_merge_head_revision"`
	InstanceRequiresMergeHeadRevision        bool     `json:"instance_requires_merge_head_revision"`
	EffectiveRequiresMergeHeadRevision       bool     `json:"effective_requires_merge_head_revision"`
	Minimum                                  int      `json:"minimum_approvals"`
	Instance                                 int      `json:"instance_minimum_approvals"`
	Effective                                int      `json:"effective_minimum_approvals"`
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
			RequireRefreshedSourceApproval *bool     `json:"require_refreshed_source_approval"`
			PullMaxCommits                 *int64    `json:"pull_max_commits"`
			RetainMergeSourceBranch        *bool     `json:"retain_merge_source_branch"`
			RequireResolvedMergeThreads    *bool     `json:"require_resolved_merge_threads"`
			RequireCodeOwnerApproval       *bool     `json:"require_code_owner_approval"`
			RequiredCheckContexts          *[]string `json:"required_check_contexts"`
			RequireMergeHeadRevision       *bool     `json:"require_merge_head_revision"`
			Minimum                        *int      `json:"minimum_approvals"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || (body.Minimum == nil && body.RequireMergeHeadRevision == nil && body.RequiredCheckContexts == nil && body.RequireResolvedMergeThreads == nil && body.RetainMergeSourceBranch == nil && body.RequireCodeOwnerApproval == nil && body.RequireRefreshedSourceApproval == nil && body.PullMaxCommits == nil) ||
			(body.Minimum != nil && (*body.Minimum < 0 || *body.Minimum > instanceconfig.MaxWebMergeApprovals)) {
			writeError(w, errInvalidOperation("supply a merge policy change; minimum approvals must be an integer between 0 and 20"))
			return
		}
		if body.PullMaxCommits != nil && (*body.PullMaxCommits < 0 || *body.PullMaxCommits > instanceconfig.MaxPullCommitLimit) {
			writeError(w, errInvalidOperation("maximum source-only commits must be between 0 and 1000"))
			return
		}
		if body.RequiredCheckContexts != nil {
			if err := revisionstatus.ValidateRequiredContexts(*body.RequiredCheckContexts); err != nil {
				writeError(w, errInvalidOperation(err.Error()))
				return
			}
			slices.Sort(*body.RequiredCheckContexts)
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
			if body.RequireRefreshedSourceApproval != nil && current.RequireRefreshedSourceApproval != *body.RequireRefreshedSourceApproval {
				updates["require_refreshed_source_approval"] = *body.RequireRefreshedSourceApproval
			}
			if body.PullMaxCommits != nil && current.PullMaxCommits != *body.PullMaxCommits {
				updates["pull_max_commits"] = *body.PullMaxCommits
			}
			if body.Minimum != nil && current.Minimum != *body.Minimum {
				updates["minimum_web_merge_approvals"] = *body.Minimum
			}
			if body.RequireMergeHeadRevision != nil && current.RequireMergeHeadRevision != *body.RequireMergeHeadRevision {
				updates["require_merge_head_revision"] = *body.RequireMergeHeadRevision
			}
			if body.RetainMergeSourceBranch != nil && current.RetainMergeSourceBranch != *body.RetainMergeSourceBranch {
				updates["retain_merge_source_branch"] = *body.RetainMergeSourceBranch
			}
			if body.RequireResolvedMergeThreads != nil && current.RequireResolvedMergeThreads != *body.RequireResolvedMergeThreads {
				updates["require_resolved_merge_threads"] = *body.RequireResolvedMergeThreads
			}
			if body.RequireCodeOwnerApproval != nil && current.RequireCodeOwnerApproval != *body.RequireCodeOwnerApproval {
				updates["require_code_owner_approval"] = *body.RequireCodeOwnerApproval
			}
			if len(updates) > 0 {
				if err := tx.Table("teams").Where("id=?", org).UpdateColumns(updates).Error; err != nil {
					return err
				}
				changed = true
			}
			if body.RequiredCheckContexts != nil && !slices.Equal(current.RequiredCheckContexts, *body.RequiredCheckContexts) {
				if err := replaceTeamRequiredRevisionChecks(tx, org, *body.RequiredCheckContexts); err != nil {
					return err
				}
				changed = true
			}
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
	view.InstanceRequiredCheckContexts = revisionstatus.UnionRequiredContexts(instanceconfig.RequiredWebMergeChecks(a.config))
	view.EffectiveRequiredCheckContexts = revisionstatus.UnionRequiredContexts(view.InstanceRequiredCheckContexts, view.RequiredCheckContexts)
	view.InstanceRequiresRefreshedSourceApproval = instanceconfig.RequireRefreshedSourceApproval(a.config)
	view.EffectiveRequiresRefreshedSourceApproval = view.InstanceRequiresRefreshedSourceApproval || view.RequireRefreshedSourceApproval
	view.InstanceRequiresCodeOwnerApproval = instanceconfig.RequireCodeOwnerApproval(a.config)
	view.EffectiveRequiresCodeOwnerApproval = view.InstanceRequiresCodeOwnerApproval || view.RequireCodeOwnerApproval
	view.InstancePullMaxCommits = a.config.PullMaxCommits()
	view.EffectivePullMaxCommits = pullcommits.EffectiveLimit(view.PullMaxCommits, view.InstancePullMaxCommits)
	view.Instance = instanceconfig.MinimumWebMergeApprovals(a.config)
	view.Effective = max(view.Minimum, view.Instance)
	view.InstanceRequiresMergeHeadRevision = instanceconfig.RequireMergeHeadRevision(a.config)
	view.EffectiveRequiresMergeHeadRevision = view.InstanceRequiresMergeHeadRevision || view.RequireMergeHeadRevision
	view.InstanceRetainsMergeSourceBranch = instanceconfig.RetainMergeSourceBranch(a.config)
	view.EffectiveRetainsMergeSourceBranch = view.InstanceRetainsMergeSourceBranch || view.RetainMergeSourceBranch
	view.InstanceRequiresResolvedMergeThreads = instanceconfig.RequireResolvedMergeThreads(a.config)
	view.EffectiveRequiresResolvedMergeThreads = view.InstanceRequiresResolvedMergeThreads || view.RequireResolvedMergeThreads
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, view)
}

func readTeamMergeGovernance(db *gorm.DB, org, actor string) (mergeGovernanceView, error) {
	var fields mergeGovernanceView
	found := db.Table("teams o").Select("o.minimum_web_merge_approvals AS minimum, o.require_merge_head_revision, o.require_resolved_merge_threads, o.retain_merge_source_branch, o.require_code_owner_approval, o.require_refreshed_source_approval, o.pull_max_commits").
		Joins("JOIN memberships m ON m.team_id=o.id AND m.user_id=? AND m.role='owner'", actor).
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("o.id=?", org).Take(&fields)
	if found.Error != nil {
		return fields, found.Error
	}
	fields.RequiredCheckContexts = []string{}
	err := db.Model(&revisionstatus.TeamRequiredCheck{}).Where("team_id=?", org).Order("status_context").
		Pluck("status_context", &fields.RequiredCheckContexts).Error
	return fields, err
}

func replaceTeamRequiredRevisionChecks(db *gorm.DB, id string, contexts []string) error {
	if err := db.Where("team_id=?", id).Delete(&revisionstatus.TeamRequiredCheck{}).Error; err != nil {
		return err
	}
	if len(contexts) == 0 {
		return nil
	}
	rows := make([]revisionstatus.TeamRequiredCheck, 0, len(contexts))
	for _, name := range contexts {
		rows = append(rows, revisionstatus.TeamRequiredCheck{TeamID: id, Context: name})
	}
	return db.Create(&rows).Error
}

func writeGovernanceError(w http.ResponseWriter, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, errPermissionDenied("only active team owners can manage merge governance"))
	} else {
		writeInternal(w, err)
	}
}
