// Package workmail delivers explicitly opted-in collaboration mail. It does not
// alter the in-app inbox, authentication or visibility rules.
package workmail

import (
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"gorm.io/gorm"
)

const IssueOpened = "issue_opened"
const deliveryLifetime = 24 * time.Hour

// PauseReason never includes relay configuration or account details.
func PauseReason(config *instanceconfig.Manager) string {
	switch {
	case config.ReadOnlyMode():
		return "Instance is read-only."
	case config == nil || config.Value(instanceconfig.EmailNotificationsEnabledKey) != true:
		return "Email notifications are disabled by the deployment operator."
	case config.SMTPSettings().Address == "":
		return "An operator must configure the SMTP relay."
	default:
		return ""
	}
}

const eligibleIssue = `r.provisioning_state = 'active' AND r.archived = FALSE AND r.issues_enabled = TRUE
	AND u.suspended = FALSE AND i.author_id <> '' AND i.author_id <> u.id AND v.verified_unix > 0`

func currentReadGrant() string {
	return "(r.visibility = 'public' OR " + repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "r", "u.id") + ")"
}

// EnqueueIssueOpened snapshots the complete audience once at the issue's
// transaction boundary. No network or per-watcher Go iteration occurs here.
func EnqueueIssueOpened(tx *gorm.DB, config *instanceconfig.Manager, issueID string, now time.Time) error {
	if PauseReason(config) != "" {
		return nil
	}
	// Canonical UTC issue/watch timestamps may contain a fractional second.
	// Normalize the suffix before comparing so an equal whole second does
	// not sort after a more recent fractional timestamp.
	return tx.Exec(`
		INSERT INTO work_email_deliveries
			(event_kind, event_id, user_id, repository_id, watch_id, preference_generation, email_generation,
			 state, created_unix, due_unix, expires_unix)
		SELECT ?, i.id, u.id, r.id, w.id, p.generation, v.generation, 'queued', ?, ?, ?
		FROM issues i
		JOIN repositories r ON r.id = i.repository_id
		JOIN repository_watches w ON w.repository_id = r.id
		JOIN users u ON u.id = w.user_id
		JOIN account_email_verifications v ON v.user_id = u.id
		JOIN work_email_preferences p ON p.user_id = u.id AND p.event_kind = ? AND p.email_generation = v.generation
		WHERE i.id = ? AND `+eligibleIssue+` AND `+currentReadGrant()+`
		AND REPLACE(REPLACE(REPLACE(w.started_at,'T',' '),'Z',''),'+00:00','') <
		    REPLACE(REPLACE(REPLACE(i.created_at,'T',' '),'Z',''),'+00:00','')
		AND NOT EXISTS (SELECT 1 FROM work_email_deliveries d WHERE d.event_kind = ? AND d.event_id = i.id AND d.user_id = u.id)`,
		IssueOpened, now.Unix(), now.Unix(), now.Add(deliveryLifetime).Unix(), IssueOpened, issueID, IssueOpened).Error
}
