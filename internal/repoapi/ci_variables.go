package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ciVariableProtocol = 1

// The legacy local/project runner and v0 shared runner do not understand
// managed variables. Exclude those repositories at dispatch, not just when
// constructing the job environment.
const ciWithoutManagedVariables = `NOT EXISTS (
	SELECT 1 FROM ci_repository_variables AS v WHERE v.repository_id=ci_pool_runs.repository_id)`

func (s *Server) registerCIVariables(mux *http.ServeMux) {
	const path = "/api/v1/repos/{repo_id}/ci-variables"
	mux.HandleFunc("GET "+path, s.listCIVariables)
	mux.HandleFunc("PUT "+path+"/{key}", s.putCIVariable)
	mux.HandleFunc("DELETE "+path+"/{key}", s.deleteCIVariable)
}

func (s *Server) variableRepository(w http.ResponseWriter, r *http.Request) (*repository, string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return nil, "", false
	}
	if !s.validStatusRepository(repo) || !s.ciVariableVault.Available() {
		fail(w, r, http.StatusConflict, "CI/CD variables require an active managed Lore repository and the shared runner service")
		return nil, "", false
	}
	return repo, actor, true
}

func loadCIVariableRecords(db *gorm.DB, repositoryID string) ([]civariable.Record, error) {
	var rows []civariable.Record
	err := db.Where("repository_id=?", repositoryID).Order("variable_name").Limit(civariable.MaxVariables + 1).Find(&rows).Error
	return rows, err
}

func (s *Server) readCIVariableDefinitions(db *gorm.DB, repositoryID string) ([]civariable.Definition, error) {
	rows, err := loadCIVariableRecords(db, repositoryID)
	if err != nil {
		return nil, err
	}
	defs := make([]civariable.Definition, 0, len(rows))
	for _, row := range rows {
		def, err := s.ciVariableVault.Open(row)
		if err != nil {
			return nil, err
		}
		defs = append(defs, def)
	}
	return defs, nil
}

func (s *Server) listCIVariables(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := s.variableRepository(w, r)
	if !ok {
		return
	}
	defs, err := s.readCIVariableDefinitions(statusDB(s.orm, r.Context()), repo.ID)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not load CI/CD variables")
		return
	}
	views := make([]civariable.View, 0, len(defs))
	for _, d := range defs {
		views = append(views, civariable.AdminView(d))
	}
	writeJSON(w, http.StatusOK, struct {
		Items []civariable.View `json:"items"`
	}{views})
}

type ciVariableInput struct {
	Kind        string  `json:"kind"`
	Visibility  string  `json:"visibility"`
	Protected   bool    `json:"protected"`
	Expand      bool    `json:"expand"`
	Description string  `json:"description"`
	Value       *string `json:"value"`
}

func (s *Server) putCIVariable(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.variableRepository(w, r)
	if !ok {
		return
	}
	key := r.PathValue("key")
	var in *ciVariableInput
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	reader.DisallowUnknownFields()
	if err := reader.Decode(&in); err != nil || in == nil || !errors.Is(reader.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid CI/CD variable request")
		return
	}
	var def civariable.Definition
	err := s.auditMutation(r.Context(), actor, repo.ID, "put_ci_variable", func(tx *Server) error {
		if err := s.ciPoolScope(r.Context(), tx.orm, repo.ID, *repo.LoreRepositoryID, actor, false); err != nil {
			return ciPoolAdminError(err)
		}
		defs, err := s.readCIVariableDefinitions(tx.orm, repo.ID)
		if err != nil {
			return err
		}
		index := -1
		for i, old := range defs {
			if old.Key == key {
				index = i
				break
			}
		}
		def = civariable.Definition{Key: key, Kind: in.Kind, Visibility: in.Visibility, Protected: in.Protected, Expand: in.Expand, Description: in.Description}
		if index >= 0 {
			if defs[index].Visibility == civariable.Hidden && def.Visibility != civariable.Hidden {
				return &apiError{http.StatusConflict, "masked and hidden variables cannot be made visible"}
			}
			def.Value = defs[index].Value
		} else if in.Value == nil {
			return &apiError{http.StatusUnprocessableEntity, "a value is required for new variables"}
		}
		if in.Value != nil {
			def.Value = *in.Value
		}
		if index < 0 {
			defs = append(defs, def)
		} else {
			defs[index] = def
		}
		if _, err := civariable.Resolve(defs, true); err != nil {
			return ciVariableValidationError(err)
		}
		row, err := s.ciVariableVault.Seal(repo.ID, def)
		if err != nil {
			return err
		}
		return tx.orm.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "repository_id"}, {Name: "variable_name"}},
			DoUpdates: clause.AssignmentColumns([]string{"kind", "visibility", "protected", "expand", "description", "ciphertext"}),
		}).Create(&row).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not save CI/CD variable")
		return
	}
	writeJSON(w, http.StatusOK, civariable.AdminView(def))
}

func (s *Server) deleteCIVariable(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.variableRepository(w, r)
	if !ok {
		return
	}
	key := r.PathValue("key")
	if err := civariable.ValidateKey(key); err != nil {
		fail(w, r, http.StatusUnprocessableEntity, "invalid CI/CD variable key")
		return
	}
	err := s.auditMutation(r.Context(), actor, repo.ID, "delete_ci_variable", func(tx *Server) error {
		if err := s.ciPoolScope(r.Context(), tx.orm, repo.ID, *repo.LoreRepositoryID, actor, false); err != nil {
			return ciPoolAdminError(err)
		}
		deleted := tx.orm.Where("repository_id=? AND variable_name=?", repo.ID, key).Delete(&civariable.Record{})
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected == 0 {
			return &apiError{http.StatusNotFound, "CI/CD variable not found"}
		}
		defs, err := s.readCIVariableDefinitions(tx.orm, repo.ID)
		if err == nil {
			_, err = civariable.Resolve(defs, true)
		}
		return ciVariableValidationError(err)
	})
	if err != nil {
		statusMutationError(w, r, err, "could not delete CI/CD variable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func ciVariableValidationError(err error) error {
	if errors.Is(err, civariable.ErrInvalid) {
		return &apiError{http.StatusUnprocessableEntity, err.Error()}
	}
	return err
}

func (s *Server) verifyProtectedCIBranchTip(ctx context.Context, repo *repository, actor, branch, revision string) (bool, error) {
	protection, err := s.inspectCIBranchPin(ctx, repo, actor, branch, revision)
	return protection != nil && *protection, err
}

// A nil verdict means the exact current native revision or its protection
// could not be proven. This is different from proven unprotected.
func (s *Server) inspectCIBranchPin(ctx context.Context, repo *repository, actor, branch, revision string) (*bool, error) {
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return nil, errStatusScope
	}
	reader, ok := s.tokens.(branchReadTokens)
	if !ok || repo.LoreRepositoryID == nil {
		return nil, errStatusScope
	}
	token, release, err := reader.LoreBranchReadToken(ctx, actor, repo.ID, *repo.LoreRepositoryID)
	if release != nil {
		defer release()
	}
	if err != nil || token == "" {
		return nil, errStatusScope
	}
	isExactHead := func() (bool, error) {
		events, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "info", branch)
		if err != nil {
			return false, err
		}
		row, active := branchFromInfo(events, branch)
		return active && strings.EqualFold(row.Revision, revision), nil
	}
	if head, err := isExactHead(); !head || err != nil {
		return nil, err
	}
	events, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "metadata", "get", "--branch", branch)
	if err != nil {
		return nil, err
	}
	protected := verifiedBranchProtection(events, branch)
	if protected == nil {
		return nil, nil
	}
	// A moving tip cannot borrow the protection status of another revision.
	if head, err := isExactHead(); !head || err != nil {
		return nil, err
	}
	return protected, nil
}

func (s *Server) checkoutCIVariables(ctx context.Context, db *gorm.DB, run cijob.PoolRun, repo *repository) ([]civariable.Payload, error) {
	defs, err := s.readCIVariableDefinitions(db, run.RepositoryID)
	if err != nil {
		return nil, err
	}
	// Managed outputs are only available for jobs without injected server
	// variables. A variable added between claim and checkout fails closed.
	if run.DAGOutputCapability != "" && len(defs) > 0 {
		return nil, &apiError{http.StatusConflict, "managed outputs require a pipeline job without CI/CD variables"}
	}

	if run.VariableProtocol == 0 && len(defs) > 0 {
		return nil, &apiError{http.StatusConflict, "this job needs a variable-capable runner"}
	}
	protected := false
	if run.ProtectedVariablePin {
		for _, def := range defs {
			if !def.Protected {
				continue
			}
			select {
			case statusVerificationSlots <- struct{}{}:
				defer func() { <-statusVerificationSlots }()
			default:
				return nil, &apiError{http.StatusServiceUnavailable, "Lore verification is busy"}
			}
			protected, err = s.verifyProtectedCIBranchTip(ctx, repo, run.ActorID, run.Branch, run.Revision)
			if err != nil || !protected {
				return nil, &apiError{http.StatusConflict, "the protected pipeline revision could not be verified"}
			}
			break
		}
	}
	return civariable.Resolve(defs, protected)
}
