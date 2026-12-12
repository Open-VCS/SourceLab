package repoapi

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func TestRefreshSourceRejectsRacingMergePinAndPermissionChanges(t *testing.T) {
	for _, value := range []struct{ name, update string }{
		{"merge claimed", "UPDATE pull_requests SET merge_revision='prepared' WHERE id=?"},
		{"new source pin", "UPDATE pull_requests SET head_revision='concurrent-pin' WHERE id=?"},
		{"closed", "UPDATE pull_requests SET state='closed' WHERE id=?"},
		{"repository archived", "UPDATE repositories SET archived=TRUE WHERE id=(SELECT repository_id FROM pull_requests WHERE id=?)"},
		{"writer downgraded", "UPDATE repository_collaborators SET role='read' WHERE repository_id=(SELECT repository_id FROM pull_requests WHERE id=?)"},
		{"writer revoked", "DELETE FROM repository_collaborators WHERE repository_id=(SELECT repository_id FROM pull_requests WHERE id=?)"},
		{"pulls disabled", "UPDATE repositories SET pulls_enabled=FALSE WHERE id=(SELECT repository_id FROM pull_requests WHERE id=?)"},
	} {
		t.Run(value.name, func(t *testing.T) {
			const remote = "lores://lore.example.test:41337"
			db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "refresh.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			if err := store.Migrate(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			seed := seedBase(t, db)
			repoID, _ := insertActiveRepository(t, db, seed, "private")
			if _, err := db.Exec("INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'write',?)",
				uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp()); err != nil {
				t.Fatal(err)
			}
			id := uuid.NewString()
			base, old, head := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("d", 64)
			source, target := strings.Repeat("c", 32), strings.Repeat("f", 32)
			if _, err := db.Exec(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,
				state,source_branch,target_branch,created_at,updated_at,source_branch_id,target_branch_id,base_revision,head_revision)
				VALUES (?,?,?,'Native pull','','open','feature','main',?,?,?,?,?,?)`,
				id, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp(), source, target, base, old); err != nil {
				t.Fatal(err)
			}
			var targetReads int
			cli := &fakeCLI{run: func(_ context.Context, _ string, _ bool, args []string) (string, error) {
				switch command := strings.Join(args, " "); {
				case strings.Contains(command, "branch info "+target):
					targetReads++
					if targetReads == 2 {
						if _, err := db.Exec(value.update, id); err != nil {
							t.Fatal(err)
						}
					}
					return fmt.Sprintf(`{"tagName":"branchInfo","data":{"id":%q,"latestRemote":%q}}`, target, base), nil
				case strings.Contains(command, "branch info "+source):
					return fmt.Sprintf(`{"tagName":"branchInfo","data":{"id":%q,"latestRemote":%q}}`, source, head), nil
				case strings.Contains(command, "history --revision "+source+"@"+head):
					return fmt.Sprintf(`{"tagName":"revisionHistoryEntry","data":{"revision":%q,"parent":[%q,""]}}
{"tagName":"revisionHistoryEntry","data":{"revision":%q,"parent":["",""]}}`, head, old, old), nil
				default:
					t.Fatalf("unexpected Lore invocation: %s", command)
					return "", nil
				}
			}}
			mux := http.NewServeMux()
			RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir(), RemoteBaseURL: remote})
			answer := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/pulls/"+id+"/refresh-source", seed.OutsiderID, map[string]string{"head_revision": old})
			var current string
			var refreshed bool
			if err := db.QueryRow("SELECT head_revision, source_refreshed FROM pull_requests WHERE id=?", id).Scan(&current, &refreshed); err != nil {
				t.Fatal(err)
			}
			if targetReads != 2 || answer.Code != http.StatusConflict || !strings.Contains(answer.Body.String(), "before refresh") || current == head || refreshed {
				t.Fatalf("lost CAS: reads=%d code=%d response=%s head=%s refreshed=%t", targetReads, answer.Code, answer.Body, current, refreshed)
			}
		})
	}
}
