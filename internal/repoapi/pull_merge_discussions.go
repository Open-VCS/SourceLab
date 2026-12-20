package repoapi

import "github.com/Open-VCS/SourceLab/internal/instanceconfig"

const mergeUnresolvedDiscussions = `EXISTS (SELECT 1 FROM pull_review_threads t
	WHERE t.pull_id=pull_requests.id AND t.resolved_at IS NULL)`

const mergeRequiresResolvedDiscussions = `(? OR EXISTS (SELECT 1 FROM repositories r
	LEFT JOIN projects p ON p.id=r.project_id LEFT JOIN teams o ON o.id=p.team_id
	WHERE r.id=pull_requests.repository_id AND (r.require_resolved_merge_threads=TRUE OR o.require_resolved_merge_threads=TRUE)))`

const mergeDiscussionPolicy = `(NOT ` + mergeRequiresResolvedDiscussions + ` OR NOT ` + mergeUnresolvedDiscussions + `)`

const unresolvedMergeDiscussionDetail = "Resolve all inline review discussions before merging."

func (s *Server) instanceRequiresResolvedDiscussions() bool {
	return instanceconfig.RequireResolvedMergeThreads(s.configuration)
}

func (s *Server) instanceMergePolicyArgs() []any {
	return append(append(s.instanceReviewPolicyArgs(), s.instanceRequiresResolvedDiscussions()), s.instanceRevisionCheckArgs()...)
}
