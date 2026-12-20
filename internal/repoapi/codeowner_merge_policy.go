package repoapi

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/Open-VCS/SourceLab/internal/mergepolicy"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
)

type codeOwnerEvidence struct {
	verified bool
	groups   [][]string
}

var mergeCodeOwnerRequired = mergepolicy.CodeOwnerRequiredSQL("pull_requests.repository_id")

// The caller reads immutable evidence outside the DB transaction. A live rule
// enabled after native preflight still blocks unless evidence was verified.
func (s *Server) codeOwnerCondition(e codeOwnerEvidence) (string, []any) {
	if !e.verified {
		return "NOT " + mergeCodeOwnerRequired, []any{instanceconfig.RequireCodeOwnerApproval(s.configuration)}
	}
	if len(e.groups) == 0 {
		return "1=1", nil
	}
	predicates := make([]string, 0, len(e.groups))
	args := append(make([]any, 0, len(e.groups)+1), instanceconfig.RequireCodeOwnerApproval(s.configuration))
	for _, names := range e.groups {
		predicates = append(predicates, "EXISTS (SELECT 1 "+mergeRelevantReviews+` AND d.verdict='approve'
   AND d.head_revision=pull_requests.head_revision AND LOWER(reviewer.username) IN ?)`)
		args = append(args, names)
	}
	return "(NOT " + mergeCodeOwnerRequired + " OR (" + strings.Join(predicates, " AND ") + "))", args
}

func (s *Server) inspectCodeOwnerPolicy(ctx context.Context, actor string, repoID string, pull mergePullRecord) (codeOwnerEvidence, mergeChecklistItem) {
	return s.inspectCodeOwners(ctx, repoID, pull, func() ([][]string, bool, error) {
		return s.codeOwnerGroups(ctx, actor, repoID, pull.BaseRevision, pull.HeadRevision)
	})
}

func (s *Server) inspectQueuedCodeOwners(ctx context.Context, j mergejob.Job, pull mergePullRecord, dir string) (codeOwnerEvidence, mergeChecklistItem) {
	return s.inspectCodeOwners(ctx, j.RepositoryID, pull, func() ([][]string, bool, error) {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		token, done, err := s.stageToken(ctx, j, false)
		if err != nil {
			return nil, false, err
		}
		defer done()
		cli, ok := s.lore.(interface {
			RunLimitedWithAccessToken(context.Context, string, string, int, ...string) (string, error)
		})
		if !ok {
			return nil, false, errCodeOwnersUnavailable
		}
		run := func(args ...string) ([]loreEvent, error) {
			raw, err := cli.RunLimitedWithAccessToken(ctx, dir, token, maxCompareOutputBytes, append([]string{"--json"}, args...)...)
			if err != nil {
				return nil, err
			}
			return parseLoreEvents(raw), nil
		}
		fetch := func() (*loreFileRead, error) {
			parent, err := os.MkdirTemp(dir, ".sourcelab-codeowners-*")
			if err != nil {
				return nil, err
			}
			file := &loreFileRead{root: parent, path: filepath.Join(parent, "rules")}
			if _, err := run("file", "write", "--path", codeOwnersFilename, "--output", file.path, "--revision", j.Base); err != nil {
				file.cleanup()
				return nil, err
			}
			return file, nil
		}
		return readCodeOwnerGroups(j.NativeID, j.Base, j.Head, run, fetch)
	})
}

func (s *Server) inspectCodeOwners(ctx context.Context, repoID string, pull mergePullRecord, load func() ([][]string, bool, error)) (codeOwnerEvidence, mergeChecklistItem) {

	var required bool
	err := s.orm.WithContext(ctx).Raw("SELECT "+mergepolicy.CodeOwnerRequiredSQL("r.id")+" FROM repositories r WHERE r.id=?",
		instanceconfig.RequireCodeOwnerApproval(s.configuration), repoID).Row().Scan(&required)
	if err != nil {
		return codeOwnerEvidence{}, mergeCheck("code_owner_approval", checkUnavailable, "Code Owner policy could not be read.")
	}
	if !required {
		return codeOwnerEvidence{}, mergeCheck("code_owner_approval", checkPassed, "Code Owner approvals are not required.")
	}
	groups, present, err := load()
	if err != nil {
		return codeOwnerEvidence{}, mergeCheck("code_owner_approval", checkUnavailable, "The pinned target CODEOWNERS rules or changed paths could not be verified.")
	}
	if !present {
		return codeOwnerEvidence{}, mergeCheck("code_owner_approval", checkFailed, "The pinned target has no root CODEOWNERS file.")
	}
	evidence := codeOwnerEvidence{verified: true, groups: groups}
	if len(groups) == 0 {
		return evidence, mergeCheck("code_owner_approval", checkPassed, "No changed path matches the pinned CODEOWNERS rules.")
	}
	eligible := []string{}
	err = s.orm.WithContext(ctx).Raw(`SELECT DISTINCT LOWER(u.username) FROM pull_requests
 JOIN repositories r ON r.id=pull_requests.repository_id
 JOIN users u ON u.suspended=FALSE AND u.id<>pull_requests.author_id
 WHERE pull_requests.id=? AND pull_requests.repository_id=? AND pull_requests.base_revision=? AND pull_requests.head_revision=? AND LOWER(u.username) IN ?
 AND `+repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "r", "u.id"), pull.ID, repoID, pull.BaseRevision, pull.HeadRevision, codeOwnerNameUnion(groups)).Scan(&eligible).Error
	if err != nil {
		return codeOwnerEvidence{}, mergeCheck("code_owner_approval", checkUnavailable, "Current Code Owner eligibility could not be verified.")
	}
	current := map[string]struct{}{}
	for _, name := range eligible {
		current[name] = struct{}{}
	}
	if !coversCodeOwnerGroups(groups, current) {
		return evidence, mergeCheck("code_owner_approval", checkFailed, "At least one matching CODEOWNERS rule has no eligible owner.")
	}
	approved, err := pinnedOwnerApprovalCoverage(s.orm.WithContext(ctx), pull.ID, repoID, pull.BaseRevision, pull.HeadRevision, groups)
	if err != nil {
		return codeOwnerEvidence{}, mergeCheck("code_owner_approval", checkUnavailable, "Current Code Owner approvals could not be verified.")
	}
	if !approved {
		return evidence, mergeCheck("code_owner_approval", checkPending, "A current Code Owner must approve this source revision for every matching rule.")
	}
	return evidence, mergeCheck("code_owner_approval", checkPassed, "All matching rules have an eligible approval for this source revision.")
}

// PreparedCodeOwnerUsernames additionally verifies both live branch tips.
// A prepared receipt whose target already advanced is read-back only.
func (s *Server) PreparedCodeOwnerUsernames(ctx context.Context, actor, repositoryID, base, head, sourceBranch, targetBranch string) ([]string, bool, error) {
	if !fullMergeHash(sourceBranch, 32) || !fullMergeHash(targetBranch, 32) || sourceBranch == targetBranch {
		return nil, false, errCodeOwnersUnavailable
	}
	repo, err := s.repositoryForView(ctx, repositoryID, actor)
	if err != nil {
		return nil, false, err
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return nil, false, err
	}
	token, err := s.accessToken(ctx, actor)
	if err != nil {
		return nil, false, err
	}
	verify := func() bool {
		// PR pages also read the native workspace for the merge checklist.
		// A concurrent read is not changed ownership: wait within the deadline
		// rather than using merge publication's immediate busy exit (Lore 55).
		src, e := s.mergeBranchTip(ctx, dir, token, sourceBranch, s.readMergeLore)
		tgt, f := s.mergeBranchTip(ctx, dir, token, targetBranch, s.readMergeLore)
		return e == nil && f == nil && strings.EqualFold(src, head) && strings.EqualFold(tgt, base)
	}
	if !verify() {
		return nil, false, errCodeOwnersUnavailable
	}
	names, present, err := s.CodeOwnerUsernames(ctx, actor, repositoryID, base, head)
	if err != nil {
		return nil, present, err
	}
	if !verify() {
		return nil, false, errCodeOwnersUnavailable
	}
	return names, present, nil
}
