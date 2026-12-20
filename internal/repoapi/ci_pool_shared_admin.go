package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ciSharedMaxGrants = 128

func (s *Server) registerCISharedAdministration(mux *http.ServeMux) {
	for scope, route := range map[string]string{
		ciSharedInstance:   "/api/v1/admin/ci-shared-runners",
		ciSharedTeam:       "/api/v1/teams/{team_id}/access-groups/{access_group_id}/ci-shared-runners",
		ciSharedRepository: "/api/v1/repos/{repo_id}/ci-shared-runners",
	} {
		mux.HandleFunc("GET "+route, s.handleCISharedRunners(scope))
		mux.HandleFunc("POST "+route, s.handleCISharedRunners(scope))
		mux.HandleFunc("DELETE "+route+"/{runner_id}", s.handleCISharedRunners(scope))
	}
	const grants = "/api/v1/repos/{repo_id}/ci-shared-runner-grants"
	mux.HandleFunc("GET "+grants, s.handleCISharedGrants)
	mux.HandleFunc("POST "+grants, s.handleCISharedGrants)
	mux.HandleFunc("DELETE "+grants+"/{grant_id}", s.handleCISharedGrants)
}

type ciSharedAdminScope struct {
	scope, id, org, actor string
}

func (s *Server) ciSharedAdminRequest(w http.ResponseWriter, r *http.Request, scope string) (ciSharedAdminScope, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	if scope == ciSharedRepository {
		repo, actor, ok := s.loadAdminRepository(w, r)
		if !ok {
			return ciSharedAdminScope{}, false
		}
		return ciSharedAdminScope{scope: scope, id: repo.ID, actor: actor}, true
	}
	actor, ok := s.caller(w, r, true)
	if !ok {
		return ciSharedAdminScope{}, false
	}
	target := ciSharedAdminScope{scope: scope, actor: actor}
	if scope == ciSharedTeam {
		target.org, target.id = r.PathValue("team_id"), r.PathValue("access_group_id")
		if !isUUID(target.org) || !isUUID(target.id) {
			fail(w, r, http.StatusNotFound, "team not found")
			return ciSharedAdminScope{}, false
		}
	}
	return target, true
}

// ciSharedAdminAuthority is repeated for each management operation. On
// mutation the first write serializes concurrent registrations in scope,
// including on SQLite, where a SELECT FOR UPDATE does not lock the row.
func (s *Server) ciSharedAdminAuthority(ctx context.Context, tx *gorm.DB, target ciSharedAdminScope, mutate bool) (nativeID, membershipID string, err error) {
	switch target.scope {
	case ciSharedInstance:
		if mutate {
			// All instance admins share this registry. Its durable lock
			// row serializes max-registration enforcement across actors.
			const lockKey = "ci_instance_runner_registry_lock"
			if err := tx.Table("app_metadata").Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "key"}},
				DoUpdates: clause.Assignments(map[string]any{"value": ""}),
			}).Create(map[string]any{
				"key": lockKey, "value": "", "updated_at": time.Now().UTC().Format(time.RFC3339Nano),
			}).Error; err != nil {
				return "", "", err
			}
			if err := tx.Exec("UPDATE users SET id=id WHERE id=?", target.actor).Error; err != nil {
				return "", "", err
			}
		}
		err = requireCIInstanceRunnerIssuer(ctx, tx, target.actor)
	case ciSharedTeam:
		if mutate {
			if err := tx.Exec("UPDATE teams SET id=id WHERE id=?", target.org).Error; err != nil {
				return "", "", err
			}
		}
		var membership struct{ ID string }
		err = ciTeamRunnerOwnerQuery(ctx, tx, ciTeamRunnerAuthority{ActorID: target.actor, TeamID: target.org, AccessGroupID: target.id}).
			Select("m.id").Take(&membership).Error
		membershipID = membership.ID
	case ciSharedRepository:
		if mutate {
			if err := tx.Exec("UPDATE repositories SET id=id WHERE id=?", target.id).Error; err != nil {
				return "", "", err
			}
		}
		repo, _, checkErr := s.checkStatusScope(ctx, tx, revisionstatus.Credential{RepositoryID: target.id, ActorID: target.actor}, mutate)
		if checkErr != nil {
			return "", "", checkErr
		}
		nativeID = *repo.LoreRepositoryID
	default:
		err = errStatusScope
	}
	return
}

type ciSharedRunnerInput struct {
	Name          string   `json:"name"`
	ExpiresInDays int      `json:"expires_in_days"`
	Executor      string   `json:"executor"`
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	Tags          []string `json:"tags"`
	RunUntagged   bool     `json:"run_untagged"`
}

type ciSharedRunnerView struct {
	cijob.SharedPoolRunner
	Tags                []string `json:"tags"`
	RegistrationBlocked bool     `json:"registration_blocked,omitempty"`
}

func sharedRunnerView(worker cijob.SharedPoolRunner) ciSharedRunnerView {
	tags := []string{}
	if worker.Tags != "" && json.Unmarshal([]byte(worker.Tags), &tags) != nil {
		tags = []string{}
	}
	return ciSharedRunnerView{SharedPoolRunner: worker, Tags: tags}
}

func applySharedRunnerInput(in ciSharedRunnerInput, worker *cijob.SharedPoolRunner) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || !validStatusText(in.Name, 80) || in.ExpiresInDays < 1 || in.ExpiresInDays > 365 {
		return &apiError{http.StatusUnprocessableEntity, "choose a runner name and expiry between 1 and 365 days"}
	}
	target := cijob.ExecutionTarget{Executor: in.Executor, OS: in.OS, Arch: in.Arch}
	if !cijob.SupportsJob(cijob.RunnerCapabilities{Target: target, RunUntagged: true}, cijob.JobRequirements{}) {
		return &apiError{http.StatusUnprocessableEntity, "choose Linux Docker (amd64 or arm64) or Kubernetes (amd64)"}
	}
	tags, err := cijob.EncodeRunnerTags(in.Tags)
	if err != nil {
		return &apiError{http.StatusUnprocessableEntity, "choose distinct valid runner tags"}
	}
	if tags == "" && !in.RunUntagged {
		return &apiError{http.StatusUnprocessableEntity, "add runner tags or enable untagged jobs"}
	}
	worker.Name, worker.Executor, worker.OS, worker.Arch = in.Name, target.Executor, target.OS, target.Arch
	worker.Tags, worker.RunUntagged = tags, in.RunUntagged
	worker.ExpiresAt = time.Now().Unix() + int64(in.ExpiresInDays)*86400
	return nil
}

func ciSharedAdminError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusForbidden, "current administration permission and an eligible scope are required")
		return
	}
	statusMutationError(w, r, err, "could not update or load runner administration")
}

func ciSharedWorkerRows(tx *gorm.DB, target ciSharedAdminScope) *gorm.DB {
	return tx.Model(&cijob.SharedPoolRunner{}).Where("scope=? AND scope_id=? AND team_id=? AND revoked_at=0", target.scope, target.id, target.org)
}

// ciReleaseSharedRuns invalidates only current, unfinished attempts. Prior
// outcomes stay attached to their original immutable run.
func ciReleaseSharedRuns(q *gorm.DB) error {
	return q.Model(&cijob.PoolRun{}).Where("finished=0").
		Updates(map[string]any{"state": "queued", "runner_id": "", "grant_id": "", "lease": "", "lease_until": 0}).Error
}

func (s *Server) handleCISharedRunners(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		target, ok := s.ciSharedAdminRequest(w, r, scope)
		if !ok {
			return
		}
		ctx := r.Context()
		db := statusDB(s.orm, ctx)
		// Check permission before validating or disclosing any scope details.
		if _, _, err := s.ciSharedAdminAuthority(ctx, db, target, false); err != nil {
			ciSharedAdminError(w, r, err)
			return
		}
		now := time.Now().Unix()
		switch r.Method {
		case http.MethodGet:
			out := []ciSharedRunnerView{}
			err := db.Transaction(func(tx *gorm.DB) error {
				nativeID, membershipID, err := s.ciSharedAdminAuthority(ctx, tx, target, false)
				if err != nil {
					return err
				}
				var rows []cijob.SharedPoolRunner
				if err := ciSharedWorkerRows(tx, target).Where("expires_at>?", now).Order("name,id").Find(&rows).Error; err != nil {
					return err
				}
				// All rows are in the same registry. Reuse the viewer's authority check
				// and resolve each other distinct issuer/binding only once per listing.
				type binding struct{ actor, native, membership string }
				blocked := map[binding]bool{{target.actor, nativeID, membershipID}: false}
				for _, row := range rows {
					key := binding{row.ActorID, row.NativeID, row.MembershipID}
					inactive, known := blocked[key]
					if !known {
						err := s.ciSharedAuthority(ctx, tx, row)
						if err != nil && !errors.Is(err, errStatusScope) && !errors.Is(err, gorm.ErrRecordNotFound) {
							return err
						}
						inactive = err != nil
						blocked[key] = inactive
					}
					item := sharedRunnerView(row)
					item.RegistrationBlocked = inactive
					out = append(out, item)
				}
				return nil
			})
			if err != nil {
				ciSharedAdminError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, out)
		case http.MethodPost:
			var in ciSharedRunnerInput
			if !decodeStatusRequest(w, r, &in) {
				return
			}
			worker := cijob.SharedPoolRunner{Scope: scope, ScopeID: target.id, TeamID: target.org, ActorID: target.actor}
			if err := applySharedRunnerInput(in, &worker); err != nil {
				ciSharedAdminError(w, r, err)
				return
			}
			id, secret, digest, err := revisionstatus.Issue()
			if err != nil {
				fail(w, r, http.StatusServiceUnavailable, "could not issue a runner credential")
				return
			}
			worker.ID, worker.Digest = id, digest
			err = db.Transaction(func(tx *gorm.DB) error {
				var err error
				worker.NativeID, worker.MembershipID, err = s.ciSharedAdminAuthority(ctx, tx, target, true)
				if err != nil {
					return err
				}
				var count int64
				if err := ciSharedWorkerRows(tx, target).Where("expires_at>?", now).Count(&count).Error; err != nil {
					return err
				}
				if count >= ciPoolMaxRunners {
					return &apiError{http.StatusConflict, "maximum active runner registrations reached"}
				}
				if err := tx.Create(&worker).Error; err != nil {
					return err
				}
				if scope == ciSharedRepository {
					return appendRepositoryAudit(tx, target.actor, target.id, "register_ci_shared_runner")
				}
				return nil
			})
			if err != nil {
				ciSharedAdminError(w, r, err)
				return
			}
			writeJSON(w, http.StatusCreated, struct {
				ciSharedRunnerView
				Token string `json:"token"`
			}{sharedRunnerView(worker), ciSharedRunnerPrefix + strings.TrimPrefix(secret, "sl_status_")})
		case http.MethodDelete:
			id := r.PathValue("runner_id")
			if !isUUID(id) {
				fail(w, r, http.StatusNotFound, "runner not found")
				return
			}
			err := db.Transaction(func(tx *gorm.DB) error {
				if _, _, err := s.ciSharedAdminAuthority(ctx, tx, target, true); err != nil {
					return err
				}
				res := ciSharedWorkerRows(tx, target).Where("id=?", id).Update("revoked_at", now)
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != 1 {
					return &apiError{http.StatusNotFound, "runner not found"}
				}
				if err := ciReleaseSharedRuns(tx.Where("runner_id=?", id)); err != nil {
					return err
				}
				if scope == ciSharedRepository {
					return appendRepositoryAudit(tx, target.actor, target.id, "revoke_ci_shared_runner")
				}
				return nil
			})
			if err != nil {
				ciSharedAdminError(w, r, err)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

type ciSharedGrantInput struct {
	Scope   string `json:"scope"`
	ScopeID string `json:"scope_id"`
}

type ciSharedGrantView struct {
	ID string `json:"id"`
	ciSharedGrantInput
	Active bool `json:"active"`
}

type ciSharedAvailableTeam struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	TeamID     string `json:"team_id"`
	Generation int64  `json:"-"`
	Epoch      string `json:"-"`
}

func ciSharedTeamLinks(tx *gorm.DB, repoID string) *gorm.DB {
	return tx.Table("access_group_repositories tr").
		Joins("JOIN repositories r ON r.id=tr.repository_id AND r.access_group_grant_generation=tr.generation").
		Joins("JOIN projects p ON p.id=r.project_id").
		Joins("JOIN teams o ON o.id=p.team_id").
		Joins("JOIN access_groups t ON t.id=tr.access_group_id AND t.team_id=o.id").
		Where("r.id=? AND r.archived=FALSE AND r.provisioning_state='active'", repoID)
}

func (s *Server) handleCISharedGrants(w http.ResponseWriter, r *http.Request) {
	target, ok := s.ciSharedAdminRequest(w, r, ciSharedRepository)
	if !ok {
		return
	}
	ctx := r.Context()
	db := statusDB(s.orm, ctx)
	if _, _, err := s.ciSharedAdminAuthority(ctx, db, target, false); err != nil {
		ciSharedAdminError(w, r, err)
		return
	}
	var in ciSharedGrantInput
	if r.Method == http.MethodPost {
		if !decodeStatusRequest(w, r, &in) {
			return
		}
		if !(in.Scope == ciSharedInstance && in.ScopeID == "" || in.Scope == ciSharedTeam && isUUID(in.ScopeID)) {
			fail(w, r, http.StatusUnprocessableEntity, "choose the instance pool or a team assigned to this repository")
			return
		}
	}
	grantID := r.PathValue("grant_id")
	if r.Method == http.MethodDelete && !isUUID(grantID) {
		fail(w, r, http.StatusNotFound, "runner grant not found")
		return
	}
	out := struct {
		Grants         []ciSharedGrantView     `json:"grants"`
		AvailableTeams []ciSharedAvailableTeam `json:"available_access_groups"`
	}{Grants: []ciSharedGrantView{}, AvailableTeams: []ciSharedAvailableTeam{}}
	var result ciSharedGrantView
	status := http.StatusOK
	err := db.Transaction(func(tx *gorm.DB) error {
		native, _, err := s.ciSharedAdminAuthority(ctx, tx, target, r.Method != http.MethodGet)
		if err != nil {
			return err
		}
		revoke := func(id string) error {
			res := tx.Where("id=? AND repository_id=?", id, target.id).Delete(&cijob.PoolShareGrant{})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return &apiError{http.StatusNotFound, "runner grant not found"}
			}
			return ciReleaseSharedRuns(tx.Where("repository_id=? AND grant_id=?", target.id, id))
		}
		switch r.Method {
		case http.MethodGet:
			if err := ciSharedTeamLinks(tx, target.id).Select("t.id,t.name,t.team_id,tr.generation,tr.assignment_epoch AS epoch").
				Order("t.name_key,t.id").Find(&out.AvailableTeams).Error; err != nil {
				return err
			}
			// Include stale opt-ins so the administrator can remove them.
			// They never authorise work and are marked inactive below.
			var grants []cijob.PoolShareGrant
			if err := tx.Where("repository_id=?", target.id).Order("scope,scope_id").Find(&grants).Error; err != nil {
				return err
			}
			var repo struct{ AccessGroupGrantGeneration int64 }
			if err := tx.Table("repositories").Where("id=?", target.id).Select("access_group_grant_generation").Take(&repo).Error; err != nil {
				return err
			}
			teams := make(map[string]ciSharedAvailableTeam, len(out.AvailableTeams))
			for _, team := range out.AvailableTeams {
				teams[team.ID] = team
			}
			for _, g := range grants {
				active := g.NativeID == native && g.Generation == repo.AccessGroupGrantGeneration
				if g.Scope == ciSharedTeam {
					team, linked := teams[g.ScopeID]
					active = active && linked && team.Generation == g.Generation && team.Epoch == g.AccessGroupEpoch
				} else {
					active = active && g.Scope == ciSharedInstance && g.ScopeID == ""
				}
				out.Grants = append(out.Grants, ciSharedGrantView{g.ID, ciSharedGrantInput{g.Scope, g.ScopeID}, active})
			}
			return nil
		case http.MethodDelete:
			if err := revoke(grantID); err != nil {
				return err
			}
			return appendRepositoryAudit(tx, target.actor, target.id, "revoke_ci_shared_runner_grant")
		case http.MethodPost:
			var scopeRow struct {
				Generation      int64
				AssignmentEpoch string
			}
			if in.Scope == ciSharedTeam {
				err := ciSharedTeamLinks(tx, target.id).Where("t.id=?", in.ScopeID).
					Select("tr.generation,tr.assignment_epoch").Take(&scopeRow).Error
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return &apiError{http.StatusUnprocessableEntity, "choose a team currently assigned to this repository"}
				}
				if err != nil {
					return err
				}
			} else if err := tx.Table("repositories").Where("id=?", target.id).Select("access_group_grant_generation AS generation").Take(&scopeRow).Error; err != nil {
				return err
			}
			var previous cijob.PoolShareGrant
			err := tx.Where("repository_id=? AND scope=? AND scope_id=?", target.id, in.Scope, in.ScopeID).Take(&previous).Error
			if err == nil {
				if previous.NativeID == native && previous.Generation == scopeRow.Generation && previous.AccessGroupEpoch == scopeRow.AssignmentEpoch {
					result = ciSharedGrantView{previous.ID, in, true}
					return nil
				}
				if err := revoke(previous.ID); err != nil {
					return err
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			} else {
				var count int64
				if err := tx.Model(&cijob.PoolShareGrant{}).Where("repository_id=?", target.id).Count(&count).Error; err != nil {
					return err
				}
				if count >= ciSharedMaxGrants {
					return &apiError{http.StatusConflict, "maximum runner sharing grants reached"}
				}
			}
			grant := cijob.PoolShareGrant{ID: uuid.NewString(), RepositoryID: target.id, Scope: in.Scope, ScopeID: in.ScopeID,
				NativeID: native, Generation: scopeRow.Generation, AccessGroupEpoch: scopeRow.AssignmentEpoch}
			if err := tx.Create(&grant).Error; err != nil {
				return err
			}
			result, status = ciSharedGrantView{grant.ID, in, true}, http.StatusCreated
			return appendRepositoryAudit(tx, target.actor, target.id, "grant_ci_shared_runner")
		}
		return nil
	})
	if err != nil {
		ciSharedAdminError(w, r, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		writeJSON(w, status, result)
	case http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	}
}
