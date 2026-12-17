package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
)

const (
	maxMergeMessageTemplate = 1000
	maxMergeMessage         = 16000
)

type pullSettings struct {
	RefreshedSourceApprovalPolicy      *mergeRequirementPolicy `json:"refreshed_source_approval_policy,omitempty" gorm:"-"`
	CodeOwnerApprovalPolicy            *mergeRequirementPolicy `json:"code_owner_approval_policy,omitempty" gorm:"-"`
	PullMaxCommits                     int64                   `json:"pull_max_commits"`
	PullCommitPolicy                   *pullCommitLimits       `json:"pull_commit_policy,omitempty" gorm:"-"`
	RequiredCheckPolicy                *requiredCheckPolicy    `json:"required_check_policy,omitempty" gorm:"-"`
	RequiredCheckContexts              []string                `json:"required_check_contexts" gorm:"-"`
	PullsEnabled                       bool                    `json:"pulls_enabled"`
	InvalidateApprovalsOnSourceRefresh bool                    `json:"invalidate_approvals_on_source_refresh"`
	ApprovalPolicy                     *approvalPolicy         `json:"approval_policy,omitempty" gorm:"-"`
	RequireMergeHeadRevision           bool                    `json:"require_merge_head_revision"`
	MergeHeadRevisionPolicy            *mergeRequirementPolicy `json:"merge_head_revision_policy,omitempty" gorm:"-"`
	RetainMergeSourceBranch            bool                    `json:"retain_merge_source_branch"`
	MergeSourceBranchPolicy            *mergeRequirementPolicy `json:"merge_source_branch_policy,omitempty" gorm:"-"`
	RequireResolvedMergeThreads        bool                    `json:"require_resolved_merge_threads"`
	MergeDiscussionPolicy              *mergeRequirementPolicy `json:"merge_discussion_policy,omitempty" gorm:"-"`
	MinimumApprovals                   int                     `json:"minimum_approvals" gorm:"column:minimum_pull_approvals"`
	MergeMessageTemplate               string                  `json:"merge_message_template" gorm:"column:merge_message_template"`
	RequireCodeOwnerApproval           bool                    `json:"require_code_owner_approval"`
}

type approvalPolicy struct {
	Instance      int `json:"instance"`
	TeamNamespace int `json:"team"`
	Effective     int `json:"effective"`
}

type mergeRequirementPolicy struct {
	Instance      bool `json:"instance"`
	TeamNamespace bool `json:"team"`
	Effective     bool `json:"effective"`
}

const mergeHeadRevisionScopes = `FROM repositories r LEFT JOIN projects p ON p.id=r.project_id
  LEFT JOIN teams o ON o.id=p.team_id WHERE r.id = ?`
const mergeHeadRevisionColumns = `r.require_merge_head_revision, COALESCE(o.require_merge_head_revision, FALSE) AS team_head_revision, r.require_resolved_merge_threads, COALESCE(o.require_resolved_merge_threads, FALSE) AS team_resolved_merge_threads`

func (s *Server) readPullSettings(ctx context.Context, repoID string) (pullSettings, error) {
	var row struct {
		Settings                     pullSettings `gorm:"embedded"`
		TeamNamespace                int
		TeamHeadRevision             bool
		TeamCodeOwnerApproval        bool
		TeamRetainsMergeSourceBranch bool
		TeamResolvedMergeThreads     bool
		TeamRefreshedSourceApproval  bool
	}
	res := s.orm.WithContext(ctx).Raw(`SELECT r.pulls_enabled, r.invalidate_approvals_on_source_refresh, COALESCE(o.require_refreshed_source_approval,FALSE) AS team_refreshed_source_approval, r.minimum_pull_approvals, r.require_code_owner_approval, COALESCE(o.require_code_owner_approval,FALSE) AS team_code_owner_approval,
		COALESCE(r.merge_message_template, '') AS merge_message_template, COALESCE(o.minimum_web_merge_approvals, 0) AS team_namespace, r.retain_merge_source_branch, COALESCE(o.retain_merge_source_branch,FALSE) AS team_retains_merge_source_branch, `+mergeHeadRevisionColumns+` `+mergeHeadRevisionScopes, repoID).Scan(&row)
	settings := row.Settings
	instance := s.instanceApprovalFloor()
	settings.ApprovalPolicy = &approvalPolicy{Instance: instance, TeamNamespace: row.TeamNamespace,
		Effective: max(instance, row.TeamNamespace, settings.MinimumApprovals)}
	if res.Error != nil {
		return settings, res.Error
	}
	instanceFresh := s.instanceRequiresRefreshedSourceApproval()
	settings.RefreshedSourceApprovalPolicy = &mergeRequirementPolicy{Instance: instanceFresh, TeamNamespace: row.TeamRefreshedSourceApproval,
		Effective: instanceFresh || row.TeamRefreshedSourceApproval || settings.InvalidateApprovalsOnSourceRefresh}
	instanceCodeOwners := instanceconfig.RequireCodeOwnerApproval(s.configuration)
	settings.CodeOwnerApprovalPolicy = &mergeRequirementPolicy{Instance: instanceCodeOwners, TeamNamespace: row.TeamCodeOwnerApproval,
		Effective: instanceCodeOwners || row.TeamCodeOwnerApproval || settings.RequireCodeOwnerApproval}
	instancePin := instanceconfig.RequireMergeHeadRevision(s.configuration)
	settings.MergeHeadRevisionPolicy = &mergeRequirementPolicy{Instance: instancePin, TeamNamespace: row.TeamHeadRevision, Effective: instancePin || row.TeamHeadRevision || settings.RequireMergeHeadRevision}
	instanceRetention := instanceconfig.RetainMergeSourceBranch(s.configuration)
	settings.MergeSourceBranchPolicy = &mergeRequirementPolicy{Instance: instanceRetention, TeamNamespace: row.TeamRetainsMergeSourceBranch,
		Effective: instanceRetention || row.TeamRetainsMergeSourceBranch || settings.RetainMergeSourceBranch}
	instanceThreads := instanceconfig.RequireResolvedMergeThreads(s.configuration)
	settings.MergeDiscussionPolicy = &mergeRequirementPolicy{Instance: instanceThreads, TeamNamespace: row.TeamResolvedMergeThreads, Effective: instanceThreads || row.TeamResolvedMergeThreads || settings.RequireResolvedMergeThreads}
	limits, err := s.readPullCommitLimits(s.orm.WithContext(ctx), repoID)
	if err != nil {
		return settings, err
	}
	settings.PullMaxCommits, settings.PullCommitPolicy = limits.Repository, &limits
	local, policy, err := s.readRequiredCheckPolicy(ctx, repoID)
	settings.RequiredCheckContexts = local
	settings.RequiredCheckPolicy = &policy
	return settings, err
}

func (s *Server) getPullSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	settings, err := s.readPullSettings(r.Context(), repo.ID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to read pull request settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) patchPullSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, caller, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var body struct {
		PullMaxCommits                     *int64    `json:"pull_max_commits"`
		RetainMergeSourceBranch            *bool     `json:"retain_merge_source_branch"`
		RequireResolvedMergeThreads        *bool     `json:"require_resolved_merge_threads"`
		RequireCodeOwnerApproval           *bool     `json:"require_code_owner_approval"`
		RequiredCheckContexts              *[]string `json:"required_check_contexts"`
		PullsEnabled                       *bool     `json:"pulls_enabled"`
		InvalidateApprovalsOnSourceRefresh *bool     `json:"invalidate_approvals_on_source_refresh"`
		RequireMergeHeadRevision           *bool     `json:"require_merge_head_revision"`
		MinimumApprovals                   *int      `json:"minimum_approvals"`
		MergeMessageTemplate               *string   `json:"merge_message_template"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid pull request settings")
		return
	}
	updates := make(map[string]any)
	if body.PullMaxCommits != nil {
		if *body.PullMaxCommits < 0 || *body.PullMaxCommits > instanceconfig.MaxPullCommitLimit {
			fail(w, r, http.StatusUnprocessableEntity, "maximum source-only commits must be between 0 and 1000")
			return
		}
		updates["pull_max_commits"] = *body.PullMaxCommits
	}
	if body.RequireCodeOwnerApproval != nil {
		updates["require_code_owner_approval"] = *body.RequireCodeOwnerApproval
	}
	if body.PullsEnabled != nil {
		updates["pulls_enabled"] = *body.PullsEnabled
	}
	if body.InvalidateApprovalsOnSourceRefresh != nil {
		updates["invalidate_approvals_on_source_refresh"] = *body.InvalidateApprovalsOnSourceRefresh
	}
	if body.RequireMergeHeadRevision != nil {
		updates["require_merge_head_revision"] = *body.RequireMergeHeadRevision
	}
	if body.RetainMergeSourceBranch != nil {
		updates["retain_merge_source_branch"] = *body.RetainMergeSourceBranch
	}
	if body.RequireResolvedMergeThreads != nil {
		updates["require_resolved_merge_threads"] = *body.RequireResolvedMergeThreads
	}
	if body.MinimumApprovals != nil {
		if *body.MinimumApprovals < 0 || *body.MinimumApprovals > instanceconfig.MaxWebMergeApprovals {
			fail(w, r, http.StatusUnprocessableEntity, "minimum approvals must be between 0 and 20")
			return
		}
		updates["minimum_pull_approvals"] = *body.MinimumApprovals
	}
	if body.MergeMessageTemplate != nil {
		template := strings.TrimSpace(strings.ReplaceAll(*body.MergeMessageTemplate, "\r\n", "\n"))
		if _, err := renderMergeMessage(template, mergePullRecord{}); err != nil {
			fail(w, r, http.StatusUnprocessableEntity, err.Error())
			return
		}
		updates["merge_message_template"] = template
	}
	if body.RequiredCheckContexts != nil {
		if err := revisionstatus.ValidateRequiredContexts(*body.RequiredCheckContexts); err != nil {
			fail(w, r, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	if len(updates) == 0 && body.RequiredCheckContexts == nil {
		fail(w, r, http.StatusUnprocessableEntity, "no pull request settings supplied")
		return
	}
	if err := s.auditMutation(r.Context(), caller, repo.ID, "update_pull_settings", func(tx *Server) error {
		if len(updates) != 0 {
			if err := tx.updateRepositorySettings(r.Context(), repo.ID, updates); err != nil {
				return err
			}
		}
		if body.RequiredCheckContexts != nil {
			return tx.replaceRequiredRevisionChecks(r.Context(), repo.ID, *body.RequiredCheckContexts)
		}
		return nil
	}); err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to save pull request settings")
		return
	}
	settings, err := s.readPullSettings(r.Context(), repo.ID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to read saved pull request settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

// Expansion is strictly single-pass. Content controlled by a pull author is
// inserted as plain text, never interpreted as another placeholder or shell.
func renderMergeMessage(template string, pull mergePullRecord) (string, error) {
	if template == "" {
		return "Merge SourceLab pull request " + pull.ID, nil
	}
	if utf8.RuneCountInString(template) > maxMergeMessageTemplate {
		return "", errors.New("merge message template must be at most 1,000 characters")
	}
	if strings.ContainsFunc(template, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return "", errors.New("merge message template contains an unsupported control character")
	}
	var rendered strings.Builder
	for {
		before, rest, ok := strings.Cut(template, "%{")
		rendered.WriteString(before)
		if !ok {
			break
		}
		name, tail, ok := strings.Cut(rest, "}")
		if !ok {
			return "", errors.New("close template variables with }")
		}
		var value string
		switch name {
		case "title":
			value = pull.Title
		case "id":
			value = pull.ID
		case "source_branch":
			value = pull.SourceBranch
		case "target_branch":
			value = pull.TargetBranch
		default:
			return "", errors.New("merge message uses an unknown template variable")
		}
		rendered.WriteString(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, value))
		if rendered.Len() > maxMergeMessage {
			return "", errors.New("expanded merge message is too long")
		}
		template = tail
	}
	message := rendered.String()
	if len(message) > maxMergeMessage {
		return "", errors.New("expanded merge message is too long")
	}
	return message, nil
}
