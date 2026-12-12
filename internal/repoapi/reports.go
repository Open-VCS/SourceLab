package repoapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const maxReportsPerDay = 5
const reportTimeFormat = "2006-01-02T15:04:05.000000000Z"

var errAlreadyReported = errors.New("open report already exists")
var errReportRate = errors.New("report rate exceeded")
var errReportAccount = errors.New("no active reporter")
var errReportSelf = errors.New("cannot report own profile")

func validReportCategory(category string) bool {
	switch category {
	case "spam", "abuse", "malware", "other":
		return true
	}
	return false
}

func (s *Server) reportRepository(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	userID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := strings.ToLower(r.PathValue("repo_id"))
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, userID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}

	owner, err := s.usernameByID(r.Context(), repo.OwnerID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not submit the report")
		return
	}
	s.submitModerationReport(w, r, userID, func(_ *gorm.DB, report *store.RepositoryReport) (string, error) {
		report.RepositoryID, report.RepositoryPath = repo.ID, owner+"/"+repo.Slug
		// Preserve the existing digest format for open repository reports.
		return repo.ID, nil
	})
}

func (s *Server) reportProfile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	s.submitModerationReport(w, r, actor, func(tx *gorm.DB, report *store.RepositoryReport) (string, error) {
		var target struct{ ID, Username string }
		err := publishedProfileAccount(activeProfileAccounts(tx), r.PathValue("username")).
			Select("u.id, u.username").Take(&target).Error
		if err != nil {
			return "", err
		}
		if target.ID == actor {
			return "", errReportSelf
		}
		report.ProfileUserID, report.ProfileUsername = &target.ID, &target.Username
		return "profile:" + target.ID, nil
	})
}

func (s *Server) submitModerationReport(w http.ResponseWriter, r *http.Request, userID string, prepareTarget func(*gorm.DB, *store.RepositoryReport) (string, error)) {
	var input struct {
		Category string `json:"category"`
		Reason   string `json:"reason"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 20<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || !errors.Is(decoder.Decode(new(json.RawMessage)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid report body")
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	numRunes := utf8.RuneCountInString(input.Reason)
	if !validReportCategory(input.Category) || numRunes < 10 || numRunes > 2000 {
		fail(w, r, http.StatusUnprocessableEntity, "choose a category and provide 10 to 2,000 characters of context")
		return
	}
	now := time.Now().UTC()
	report := store.RepositoryReport{
		ID: uuid.NewString(), ReporterID: userID, Category: input.Category, Reason: input.Reason,
		Status: "open", CreatedAt: now.Format(reportTimeFormat),
	}
	// Serialize submissions by reporter, including across VersionLab workers.
	// SQLite starts a write transaction with a no-op; SQL databases with row
	// locking select the specific account FOR UPDATE.
	err := s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "sqlite" {
			if err := tx.Exec("UPDATE users SET id = id WHERE id = ?", userID).Error; err != nil {
				return err
			}
		}
		var account struct {
			ID        string
			Suspended bool
		}
		err := tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id, suspended").Where("id = ?", userID).Take(&account).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || account.Suspended {
			return errReportAccount
		}
		if err != nil {
			return err
		}
		target, err := prepareTarget(tx, &report)
		if err != nil {
			return err
		}
		hash := sha256.Sum256([]byte(target + ":" + userID))
		key := hex.EncodeToString(hash[:])
		report.PendingKey = &key
		var count int64
		if err := tx.Model(&store.RepositoryReport{}).Where("pending_key = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return errAlreadyReported
		}
		if err := tx.Model(&store.RepositoryReport{}).Where("reporter_id = ? AND created_at >= ?", userID, now.Add(-24*time.Hour).Format(reportTimeFormat)).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxReportsPerDay {
			return errReportRate
		}
		return tx.Create(&report).Error
	})
	switch {
	case errors.Is(err, errAlreadyReported):
		fail(w, r, http.StatusConflict, "you already have an open report for this target")
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(w, r, http.StatusNotFound, "profile not found")
	case errors.Is(err, errReportSelf):
		fail(w, r, http.StatusUnprocessableEntity, "you cannot report your own profile")
	case errors.Is(err, errReportRate):
		fail(w, r, http.StatusTooManyRequests, "you can submit up to five reports in 24 hours")
	case errors.Is(err, errReportAccount):
		fail(w, r, http.StatusForbidden, "an active account is required")
	case err != nil:
		fail(w, r, http.StatusInternalServerError, "could not submit the report")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
