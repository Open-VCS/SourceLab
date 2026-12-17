package issueapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxIssueFields  = 24
	maxFieldChoices = 30
	fieldText       = "text"
	fieldInteger    = "integer"
	fieldBoolean    = "boolean"
	fieldDate       = "date"
	fieldSelect     = "select"
)

var errIssueFieldInput = errors.New("invalid issue field")

type fieldChoiceView struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Archived bool   `json:"archived"`
}

type issueFieldDefinitionView struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Kind     string            `json:"kind"`
	Revision int64             `json:"revision"`
	Archived bool              `json:"archived"`
	Choices  []fieldChoiceView `json:"choices"`
}

type issueFieldDefinitionsView struct {
	Fields      []issueFieldDefinitionView `json:"fields"`
	CanEdit     bool                       `json:"can_edit"`
	Restriction string                     `json:"restriction"`
	Limit       int                        `json:"limit"`
	ChoiceLimit int                        `json:"choice_limit"`
}

type issueFieldChoiceInput struct {
	ID       string `json:"id,omitempty"`
	Label    string `json:"label"`
	Archived bool   `json:"archived"`
}

type issueFieldDefinitionInput struct {
	Name     string                  `json:"name"`
	Kind     string                  `json:"kind,omitempty"`
	Revision int64                   `json:"revision,omitempty"`
	Archived *bool                   `json:"archived,omitempty"`
	Choices  []issueFieldChoiceInput `json:"choices"`
}

func issueFieldInput(message string) error {
	return fmt.Errorf("%w: %s", errIssueFieldInput, message)
}

func writeIssueFieldError(w http.ResponseWriter, err error) {
	if errors.Is(err, errIssueFieldInput) {
		writeError(w, http.StatusUnprocessableEntity, strings.TrimPrefix(err.Error(), errIssueFieldInput.Error()+": "))
		return
	}
	writeStoreError(w, err)
}

func issueFieldLabel(value string, max int) (string, bool) {
	value = strings.TrimSpace(value)
	return value, utf8.ValidString(value) && value != "" && utf8.RuneCountInString(value) <= max &&
		strings.IndexFunc(value, unicode.IsControl) == -1
}

func validIssueFieldKind(kind string) bool {
	switch kind {
	case fieldText, fieldInteger, fieldBoolean, fieldDate, fieldSelect:
		return true
	default:
		return false
	}
}

func (s *sqlStore) issueFieldGrant(ctx context.Context, repo, issue, actor string, required permission) (repositoryGrant, error) {
	grant, err := s.resolveRepositoryGrant(ctx, repo, actor)
	if err != nil {
		return grant, err
	}
	if !grant.allows(permViewRepository) {
		return grant, fmt.Errorf("%w: repository or issue not found", errNotFound)
	}
	if actor != "" {
		var active bool
		if err := s.orm.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND suspended=FALSE)", actor).Row().Scan(&active); err != nil {
			return grant, err
		}
		if !active {
			return grant, fmt.Errorf("%w: repository or issue not found", errNotFound)
		}
	}
	if !grant.issuesEnabled {
		return grant, errIssuesDisabled
	}
	if issue != "" {
		if err := s.issueInRepository(ctx, repo, issue); err != nil {
			return grant, err
		}
	}
	if required != permViewRepository && (actor == "" || !grant.allows(required)) {
		return grant, errForbidden
	}
	return grant, nil
}

func issueFieldRestriction(config *instanceconfig.Manager, grant repositoryGrant, allowed bool) string {
	switch {
	case config.ReadOnlyMode():
		return "This SourceLab instance is read-only."
	case grant.archived:
		return "This repository is archived."
	case !allowed:
		return "Repository write access is required to edit issue fields."
	default:
		return ""
	}
}

func (s *sqlStore) issueFieldTransaction(ctx context.Context, repo string, mutate func(*sqlStore) error) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The repository row is the common issue lifecycle/deletion write fence.
		// SQLite needs the first statement to write, before any consistent read.
		if err := lockIssueRelationships(tx, repo); err != nil {
			return err
		}
		other := *s
		other.orm = tx
		return mutate(&other)
	})
}

func issueFieldAudit(tx *gorm.DB, repo, actor, action string) error {
	return tx.Table("repository_audit_events").Create(map[string]any{
		"id": uuid.NewString(), "repository_id": repo, "actor_id": actor, "action": action,
		"occurred_at": time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z"),
	}).Error
}

func fieldDefinitionView(row slstore.IssueFieldDefinition, choices []slstore.IssueFieldChoice) issueFieldDefinitionView {
	item := issueFieldDefinitionView{row.ID, row.Name, row.Kind, row.Revision, row.Archived, make([]fieldChoiceView, 0, len(choices))}
	for _, choice := range choices {
		item.Choices = append(item.Choices, fieldChoiceView{choice.ID, choice.Label, choice.Archived})
	}
	return item
}

func loadFieldDefinitions(tx *gorm.DB, repo string) ([]slstore.IssueFieldDefinition, map[string][]slstore.IssueFieldChoice, error) {
	var definitions []slstore.IssueFieldDefinition
	if err := tx.Where("repository_id=?", repo).Order("name,id").Limit(maxIssueFields + 1).Find(&definitions).Error; err != nil {
		return nil, nil, err
	}
	if len(definitions) > maxIssueFields {
		return nil, nil, errors.New("issue field definitions exceed repository limit")
	}
	var options []slstore.IssueFieldChoice
	if err := tx.Where("repository_id=?", repo).Order("field_id,position,id").
		Limit(maxIssueFields*maxFieldChoices + 1).Find(&options).Error; err != nil {
		return nil, nil, err
	}
	if len(options) > maxIssueFields*maxFieldChoices {
		return nil, nil, errors.New("issue field choices exceed repository limit")
	}
	byField := make(map[string][]slstore.IssueFieldChoice)
	for _, option := range options {
		byField[option.FieldID] = append(byField[option.FieldID], option)
	}
	return definitions, byField, nil
}

func (s *sqlStore) readIssueFieldDefinitions(ctx context.Context, repo, actor string, config *instanceconfig.Manager) (issueFieldDefinitionsView, error) {
	out := issueFieldDefinitionsView{Fields: []issueFieldDefinitionView{}, Limit: maxIssueFields, ChoiceLimit: maxFieldChoices}
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		view := *s
		view.orm = tx
		grant, err := view.issueFieldGrant(ctx, repo, "", actor, permAdministerRepository)
		if err != nil {
			return err
		}
		out.Restriction = issueFieldRestriction(config, grant, true)
		out.CanEdit = out.Restriction == ""
		fields, choices, err := loadFieldDefinitions(tx, repo)
		if err != nil {
			return err
		}
		for _, field := range fields {
			out.Fields = append(out.Fields, fieldDefinitionView(field, choices[field.ID]))
		}
		return nil
	})
	return out, err
}

func desiredIssueFieldChoices(repo string, definition slstore.IssueFieldDefinition, inputs []issueFieldChoiceInput, old []slstore.IssueFieldChoice) ([]slstore.IssueFieldChoice, error) {
	if definition.Kind != fieldSelect && len(inputs) != 0 {
		return nil, issueFieldInput("only a single-select field accepts choices")
	}
	if len(inputs) > maxFieldChoices {
		return nil, issueFieldInput("a single-select field can have up to 30 choices, including archived choices")
	}
	existing := make(map[string]slstore.IssueFieldChoice, len(old))
	for _, option := range old {
		existing[option.ID] = option
	}
	var labels []string
	var active int
	choices := make([]slstore.IssueFieldChoice, 0, len(inputs))
	for position, input := range inputs {
		label, ok := issueFieldLabel(input.Label, 60)
		if !ok {
			return nil, issueFieldInput("each choice needs a single-line label of up to 60 characters")
		}
		if slices.ContainsFunc(labels, func(other string) bool { return strings.EqualFold(other, label) }) {
			return nil, issueFieldInput("choice labels must be distinct")
		}
		labels = append(labels, label)
		id := strings.ToLower(input.ID)
		if id == "" {
			id = uuid.NewString()
			if input.Archived {
				return nil, issueFieldInput("new choices cannot start archived")
			}
		} else {
			if _, ok := existing[id]; !ok {
				return nil, issueFieldInput("a choice does not belong to this field")
			}
			delete(existing, id)
		}
		if !input.Archived {
			active++
		}
		choices = append(choices, slstore.IssueFieldChoice{
			RepositoryID: repo, FieldID: definition.ID, ID: id, Label: label, Archived: input.Archived, Position: position,
		})
	}
	if len(existing) != 0 {
		return nil, issueFieldInput("archive an existing choice rather than removing it")
	}
	if definition.Kind == fieldSelect && active == 0 && !definition.Archived {
		return nil, issueFieldInput("an active single-select field needs at least one active choice")
	}
	return choices, nil
}

func (s *sqlStore) saveIssueFieldDefinition(ctx context.Context, repo, id, actor string, input issueFieldDefinitionInput) (issueFieldDefinitionView, error) {
	var out issueFieldDefinitionView
	name, valid := issueFieldLabel(input.Name, 80)
	if !valid {
		return out, issueFieldInput("enter a single-line field name of up to 80 characters")
	}
	create := id == ""
	err := s.issueFieldTransaction(ctx, repo, func(view *sqlStore) error {
		grant, err := view.issueFieldGrant(ctx, repo, "", actor, permAdministerRepository)
		if err != nil {
			return err
		}
		if grant.archived {
			return fmt.Errorf("%w: archived repositories cannot change issue field definitions", errForbidden)
		}
		tx := view.orm
		all, byField, err := loadFieldDefinitions(tx, repo)
		if err != nil {
			return err
		}

		var next slstore.IssueFieldDefinition
		var previous slstore.IssueFieldDefinition
		var old []slstore.IssueFieldChoice
		if create {
			if len(all) >= maxIssueFields {
				return fmt.Errorf("%w: this repository already has 24 issue fields, including archived fields", errConflict)
			}
			if !validIssueFieldKind(input.Kind) || input.Revision != 0 || (input.Archived != nil && *input.Archived) {
				return issueFieldInput("choose a supported type for a new active field")
			}
			next = slstore.IssueFieldDefinition{RepositoryID: repo, ID: uuid.NewString(), Name: name, Kind: input.Kind, Revision: 1}
		} else {
			index := slices.IndexFunc(all, func(row slstore.IssueFieldDefinition) bool { return row.ID == id })
			if index < 0 {
				return fmt.Errorf("%w: issue field not found", errNotFound)
			}
			previous = all[index]
			if input.Revision != previous.Revision {
				return fmt.Errorf("%w: the field definition changed; refresh before saving", errConflict)
			}
			if input.Archived == nil || (input.Kind != "" && input.Kind != previous.Kind) {
				return issueFieldInput("supply the archive state; field types cannot change")
			}
			next = previous
			next.Name, next.Archived = name, *input.Archived
			old = byField[id]
		}
		if slices.ContainsFunc(all, func(row slstore.IssueFieldDefinition) bool {
			return row.ID != id && strings.EqualFold(row.Name, name)
		}) {
			return fmt.Errorf("%w: that issue field name is already in use", errConflict)
		}
		choices, err := desiredIssueFieldChoices(repo, next, input.Choices, old)
		if err != nil {
			return err
		}
		if !create && next == previous && slices.Equal(old, choices) {
			out = fieldDefinitionView(next, choices)
			return nil
		}
		action := "create_issue_field"
		if create {
			if err := tx.Create(&next).Error; err != nil {
				return err
			}
		} else {
			action = "update_issue_field"
			next.Revision++
			result := tx.Model(&slstore.IssueFieldDefinition{}).Where("repository_id=? AND id=? AND revision=?", repo, id, previous.Revision).
				Updates(map[string]any{"name": next.Name, "archived": next.Archived, "revision": next.Revision})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("%w: the field definition changed; refresh before saving", errConflict)
			}
		}
		for _, choice := range choices {
			index := slices.IndexFunc(old, func(item slstore.IssueFieldChoice) bool { return item.ID == choice.ID })
			if index < 0 {
				if err := tx.Create(&choice).Error; err != nil {
					return err
				}
			} else if old[index] != choice {
				if err := tx.Model(&slstore.IssueFieldChoice{}).Where("repository_id=? AND field_id=? AND id=?", repo, next.ID, choice.ID).
					Updates(map[string]any{"label": choice.Label, "archived": choice.Archived, "position": choice.Position}).Error; err != nil {
					return err
				}
			}
		}
		out = fieldDefinitionView(next, choices)
		return issueFieldAudit(tx, repo, actor, action)
	})
	return out, err
}
