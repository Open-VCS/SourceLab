package adminapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var errConfigurationAuditUnavailable = errors.New("configuration audit log is unavailable")

const configurationHistoryPageSize = 25

var configurationHistoryKey = regexp.MustCompile(`^([a-z][a-z0-9_]*\.)+[a-z][a-z0-9_]*$`)

// updateConfigurationAudited uses the same TOML writer for both HTTP APIs.
// TOML and SQL cannot share a transaction. First durably record the intent;
// only mark it saved after the writer confirms the atomic replacement.
func (s *server) updateConfigurationAudited(ctx context.Context, actor, revision string, changes map[string]json.RawMessage, source string) (instanceconfig.Snapshot, error) {
	db := s.orm.Session(&gorm.Session{Logger: logger.Discard})
	return s.opts.Configuration.UpdateWithJournal(revision, changes, func(keys []string) (func(error), error) {
		row := store.AdminConfigurationAudit{
			ActorID: actor, Source: source, Outcome: "pending",
			SettingKeys: strings.Join(keys, "\n"), OccurredAt: formatTimestamp(s.now()),
		}
		auditCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := db.WithContext(auditCtx).Create(&row).Error; err != nil {
			log.Print("sourcelab: could not record configuration audit intent")
			return nil, errConfigurationAuditUnavailable
		}
		return func(writeErr error) {
			outcome := "saved"
			if writeErr != nil {
				// A failed directory sync can follow the rename, so do not
				// claim the old file definitely remains on disk.
				outcome = "unconfirmed"
			}
			finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			result := db.WithContext(finalCtx).Model(&store.AdminConfigurationAudit{}).
				Where("id = ?", row.ID).UpdateColumn("outcome", outcome)
			if result.Error != nil || result.RowsAffected != 1 {
				log.Printf("sourcelab: could not finalize configuration audit entry id=%d outcome=%s", row.ID, outcome)
			}
		}, nil
	})
}

type configurationHistoryEntry struct {
	ID            string   `json:"id"`
	ActorID       string   `json:"actor_id"`
	ActorUsername string   `json:"actor_username,omitempty"`
	Source        string   `json:"source"`
	Outcome       string   `json:"outcome"`
	SettingKeys   []string `json:"setting_keys"`
	OccurredAt    string   `json:"occurred_at"`
}

func (s *server) getConfigurationHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	q := s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard}).
		Model(&store.AdminConfigurationAudit{}).
		Select("admin_configuration_audit.*, COALESCE(users.username, '') AS actor_username").
		Joins("LEFT JOIN users ON users.id = admin_configuration_audit.actor_id").
		Order("admin_configuration_audit.id DESC").Limit(configurationHistoryPageSize + 1)
	if before := r.URL.Query().Get("before"); before != "" {
		id, err := strconv.ParseInt(before, 10, 64)
		if err != nil || id < 1 {
			writeError(w, http.StatusBadRequest, "invalid configuration history cursor")
			return
		}
		q = q.Where("admin_configuration_audit.id < ?", id)
	}
	query := r.URL.Query()
	outcome := query.Get("outcome")
	switch outcome {
	case "":
	case "saved", "pending", "unconfirmed":
		q = q.Where("admin_configuration_audit.outcome = ?", outcome)
	default:
		writeError(w, http.StatusBadRequest, "invalid configuration history outcome")
		return
	}
	if key := query.Get("setting_key"); key != "" {
		if len(key) > 128 || !configurationHistoryKey.MatchString(key) {
			writeError(w, http.StatusBadRequest, "use an exact setting key, such as instance.name")
			return
		}
		// Keys are stored as newline-separated identifiers. Match the whole
		// key at either edge or between newlines; underscores are literal.
		escaped := strings.ReplaceAll(key, "_", "!_")
		q = q.Where(`(admin_configuration_audit.setting_keys = ?
			OR admin_configuration_audit.setting_keys LIKE ? ESCAPE '!'
			OR admin_configuration_audit.setting_keys LIKE ? ESCAPE '!'
			OR admin_configuration_audit.setting_keys LIKE ? ESCAPE '!')`,
			key, escaped+"\n%", "%\n"+escaped, "%\n"+escaped+"\n%")
	}
	from, through := query.Get("from"), query.Get("through")
	for _, day := range []string{from, through} {
		if day == "" {
			continue
		}
		parsed, err := time.Parse(time.DateOnly, day)
		if err != nil || parsed.Year() < 1 || parsed.Year() > 9998 || parsed.Format(time.DateOnly) != day {
			writeError(w, http.StatusBadRequest, "history dates must be valid YYYY-MM-DD dates")
			return
		}
	}
	if from != "" && through != "" && from > through {
		writeError(w, http.StatusBadRequest, "history start date must not follow the end date")
		return
	}
	if from != "" {
		q = q.Where("admin_configuration_audit.occurred_at >= ?", from)
	}
	if through != "" {
		day, _ := time.Parse(time.DateOnly, through)
		q = q.Where("admin_configuration_audit.occurred_at < ?", day.AddDate(0, 0, 1).Format(time.DateOnly))
	}
	var rows []struct {
		store.AdminConfigurationAudit
		ActorUsername string
	}
	if err := q.Scan(&rows).Error; err != nil {
		log.Print("sourcelab: unable to read configuration audit history")
		writeError(w, http.StatusInternalServerError, "unable to read configuration audit history")
		return
	}
	response := struct {
		Entries    []configurationHistoryEntry `json:"entries"`
		NextBefore string                      `json:"next_before,omitempty"`
	}{Entries: make([]configurationHistoryEntry, 0, min(len(rows), configurationHistoryPageSize))}
	if len(rows) > configurationHistoryPageSize {
		rows = rows[:configurationHistoryPageSize]
		response.NextBefore = strconv.FormatInt(rows[len(rows)-1].ID, 10)
	}
	for _, row := range rows {
		response.Entries = append(response.Entries, configurationHistoryEntry{
			ID: strconv.FormatInt(row.ID, 10), ActorID: row.ActorID, ActorUsername: row.ActorUsername,
			Source: row.Source, Outcome: row.Outcome, SettingKeys: strings.Split(row.SettingKeys, "\n"), OccurredAt: row.OccurredAt,
		})
	}
	writeJSON(w, http.StatusOK, response)
}
