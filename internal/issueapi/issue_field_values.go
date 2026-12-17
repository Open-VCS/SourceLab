package issueapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

const maxIssueFieldInteger = 1_000_000_000

type issueFieldValueView struct {
	Definition issueFieldDefinitionView `json:"definition"`
	Revision   int64                    `json:"revision"`
	Value      any                      `json:"value"`
}

type issueFieldValuesView struct {
	Fields      []issueFieldValueView `json:"fields"`
	CanEdit     bool                  `json:"can_edit"`
	Restriction string                `json:"restriction"`
}

type issueFieldValueInput struct {
	DefinitionRevision int64           `json:"definition_revision"`
	Revision           *int64          `json:"revision"`
	Value              json.RawMessage `json:"value"`
}

func storedIssueFieldValue(value slstore.IssueFieldValue, kind string) any {
	switch kind {
	case fieldText:
		if value.TextValue != nil {
			return *value.TextValue
		}
	case fieldInteger:
		if value.IntegerValue != nil {
			return *value.IntegerValue
		}
	case fieldBoolean:
		if value.BooleanValue != nil {
			return *value.BooleanValue
		}
	case fieldDate:
		if value.DateValue != nil {
			return *value.DateValue
		}
	case fieldSelect:
		if value.ChoiceID != nil {
			return *value.ChoiceID
		}
	}
	return nil
}

func issueFieldValueFor(kind string, choices []slstore.IssueFieldChoice, raw json.RawMessage) (slstore.IssueFieldValue, error) {
	var out slstore.IssueFieldValue
	if len(raw) == 0 {
		return out, issueFieldInput("supply a field value, or null to clear it")
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return out, nil
	}
	switch kind {
	case fieldText:
		var data string
		if err := json.Unmarshal(raw, &data); err != nil {
			return out, issueFieldInput("enter single-line text")
		}
		value, ok := issueFieldLabel(data, 240)
		if !ok {
			return out, issueFieldInput("enter up to 240 characters on one line or clear the field")
		}
		out.TextValue = &value
	case fieldInteger:
		var value int64
		if err := json.Unmarshal(raw, &value); err != nil || value < -maxIssueFieldInteger || value > maxIssueFieldInteger {
			return out, issueFieldInput("enter a whole number between −1,000,000,000 and 1,000,000,000")
		}
		out.IntegerValue = &value
	case fieldBoolean:
		var value bool
		if err := json.Unmarshal(raw, &value); err != nil {
			return out, issueFieldInput("select Yes or No, or clear the field")
		}
		out.BooleanValue = &value
	case fieldDate:
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return out, issueFieldInput("enter a date in YYYY-MM-DD format")
		}
		date, err := time.Parse(time.DateOnly, value)
		if err != nil || date.Year() == 0 || date.Format(time.DateOnly) != value {
			return out, issueFieldInput("enter a valid date in YYYY-MM-DD format")
		}
		out.DateValue = &value
	case fieldSelect:
		var value string
		if err := json.Unmarshal(raw, &value); err != nil || !validUUID(value) {
			return out, issueFieldInput("select an available choice")
		}
		value = strings.ToLower(value)
		for _, choice := range choices {
			if choice.ID == value && !choice.Archived {
				out.ChoiceID = &value
				return out, nil
			}
		}
		return out, issueFieldInput("select an active choice from this field")
	default:
		return out, issueFieldInput("unsupported issue field type")
	}
	return out, nil
}

func (s *sqlStore) readIssueFieldValues(ctx context.Context, repo, issue, actor string, config *instanceconfig.Manager) (issueFieldValuesView, error) {
	out := issueFieldValuesView{Fields: []issueFieldValueView{}}
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		view := *s
		view.orm = tx
		grant, err := view.issueFieldGrant(ctx, repo, issue, actor, permViewRepository)
		if err != nil {
			return err
		}
		out.Restriction = issueFieldRestriction(config, grant, actor != "" && grant.allows(permWriteRepository))
		out.CanEdit = out.Restriction == ""
		definitions, choices, err := loadFieldDefinitions(tx, repo)
		if err != nil {
			return err
		}
		var rows []slstore.IssueFieldValue
		if err := tx.Where("repository_id=? AND issue_id=?", repo, issue).Limit(maxIssueFields + 1).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) > maxIssueFields {
			return errors.New("issue field values exceed repository limit")
		}
		values := make(map[string]slstore.IssueFieldValue, len(rows))
		for _, row := range rows {
			values[row.FieldID] = row
		}
		for _, definition := range definitions {
			record := values[definition.ID]
			value := storedIssueFieldValue(record, definition.Kind)
			if definition.Archived && value == nil {
				continue
			}
			out.Fields = append(out.Fields, issueFieldValueView{fieldDefinitionView(definition, choices[definition.ID]), record.Revision, value})
		}
		return nil
	})
	return out, err
}

func (s *sqlStore) saveIssueFieldValue(ctx context.Context, repo, issue, field, actor string, input issueFieldValueInput) (issueFieldValueView, error) {
	var out issueFieldValueView
	err := s.issueFieldTransaction(ctx, repo, func(view *sqlStore) error {
		grant, err := view.issueFieldGrant(ctx, repo, issue, actor, permWriteRepository)
		if err != nil {
			return err
		}
		if grant.archived {
			return fmt.Errorf("%w: archived repositories cannot change issue fields", errForbidden)
		}
		tx := view.orm
		var definition slstore.IssueFieldDefinition
		err = tx.Where("repository_id=? AND id=?", repo, field).Take(&definition).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: issue field not found", errNotFound)
		}
		if err != nil {
			return err
		}
		if definition.Archived {
			return fmt.Errorf("%w: this field was archived; refresh before editing", errConflict)
		}
		if definition.Revision != input.DefinitionRevision {
			return fmt.Errorf("%w: the field definition changed; refresh before editing", errConflict)
		}
		var choices []slstore.IssueFieldChoice
		if definition.Kind == fieldSelect {
			if err := tx.Where("repository_id=? AND field_id=?", repo, field).Order("position,id").Limit(maxFieldChoices + 1).Find(&choices).Error; err != nil {
				return err
			}
			if len(choices) > maxFieldChoices {
				return errors.New("issue field choices exceed field limit")
			}
		}
		next, err := issueFieldValueFor(definition.Kind, choices, input.Value)
		if err != nil {
			return err
		}
		var old slstore.IssueFieldValue
		where := "repository_id=? AND issue_id=? AND field_id=?"
		err = tx.Where(where, repo, issue, field).Take(&old).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if old.Revision != *input.Revision {
			return fmt.Errorf("%w: the field value changed; refresh before editing", errConflict)
		}
		value := storedIssueFieldValue(next, definition.Kind)
		out = issueFieldValueView{fieldDefinitionView(definition, choices), old.Revision, value}
		if value == storedIssueFieldValue(old, definition.Kind) {
			return nil
		}
		next.RepositoryID, next.IssueID, next.FieldID, next.Revision = repo, issue, field, old.Revision+1
		if old.Revision == 0 {
			if err := tx.Create(&next).Error; err != nil {
				return err
			}
		} else {
			result := tx.Model(&slstore.IssueFieldValue{}).Where(where+" AND revision=?", repo, issue, field, old.Revision).
				Updates(map[string]any{
					"revision": next.Revision, "text_value": next.TextValue, "integer_value": next.IntegerValue,
					"boolean_value": next.BooleanValue, "date_value": next.DateValue, "choice_id": next.ChoiceID,
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("%w: the field value changed; refresh before editing", errConflict)
			}
		}
		out.Revision = next.Revision
		action := "set_issue_field"
		if value == nil {
			action = "clear_issue_field"
		}
		return issueFieldAudit(tx, repo, actor, action)
	})
	return out, err
}
