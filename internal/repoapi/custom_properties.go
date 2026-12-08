package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxCustomProperties = 20
const maxCustomPropertyText = 250

var customPropertyName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_. -]{0,39}$`)

type customProperty struct {
	Name  string `json:"name"`
	Value any    `json:"value"`
}

type customPropertiesResponse struct {
	Revision   string           `json:"revision"`
	Properties []customProperty `json:"properties"`
}

func decodeProperties(r io.Reader) (customPropertiesResponse, error) {
	var input customPropertiesResponse
	decoder := json.NewDecoder(r)
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return input, errors.New("invalid custom properties payload")
	}
	return input, nil
}

func normalizeCustomProperties(input []customProperty) ([]customProperty, error) {
	if input == nil || len(input) > maxCustomProperties {
		return nil, errors.New("provide a list with at most 20 custom properties")
	}
	result := make([]customProperty, 0, len(input))
	seen := make(map[string]bool, len(input))
	for _, property := range input {
		property.Name = strings.TrimSpace(property.Name)
		key := strings.ToLower(property.Name)
		if !customPropertyName.MatchString(property.Name) {
			return nil, errors.New("use property names of 1 to 40 letters, digits, spaces, underscores, periods or hyphens, starting with a letter")
		}
		if seen[key] {
			return nil, errors.New("property names must be unique, ignoring case")
		}
		seen[key] = true
		switch value := property.Value.(type) {
		case string:
			if utf8.RuneCountInString(value) > maxCustomPropertyText || strings.ContainsFunc(value, unicode.IsControl) {
				return nil, errors.New("text property values must contain at most 250 characters and no control characters")
			}
		case bool:
			// Boolean values remain distinct from text and numbers.
		case json.Number:
			number, err := value.Float64()
			if err != nil || math.IsNaN(number) || math.IsInf(number, 0) || math.Abs(number) > 9_007_199_254_740_991 {
				return nil, errors.New("number property values must be finite and within JavaScript's safe integer range")
			}
			value = json.Number(strconv.FormatFloat(number, 'g', -1, 64))
			property.Value = value
		default:
			return nil, errors.New("property values must be text, a number, or a boolean")
		}
		result = append(result, property)
	}
	return result, nil
}

func customPropertiesSnapshot(raw string) (customPropertiesResponse, error) {
	result := customPropertiesResponse{Properties: []customProperty{}}
	token := sha256.Sum256([]byte(raw))
	result.Revision = hex.EncodeToString(token[:])
	if raw == "" {
		return result, nil
	}
	reader := json.NewDecoder(strings.NewReader(raw))
	reader.UseNumber()
	if err := reader.Decode(&result.Properties); err != nil {
		return result, errors.New("stored custom properties are invalid")
	}
	properties, err := normalizeCustomProperties(result.Properties)
	result.Properties = properties
	return result, err
}

// The metadata shares the repository row and is cleared by existing repository
// deletion. The nullable field is additive for installations with prior data.
func (s *Server) customPropertiesValue(ctx context.Context, id string) (string, string, error) {
	var raw, token string
	err := s.orm.WithContext(ctx).Raw("SELECT COALESCE(custom_properties, ''), COALESCE(custom_properties_revision, '') FROM repositories WHERE id = ?", id).Row().Scan(&raw, &token)
	return raw, token, err
}

func (s *Server) getCustomProperties(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	if _, err := s.repositoryForView(r.Context(), id, callerID); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	raw, _, err := s.customPropertiesValue(r.Context(), id)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to read custom properties")
		return
	}
	snapshot, err := customPropertiesSnapshot(raw)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to read custom properties")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) replaceCustomProperties(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, callerID, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	input, err := decodeProperties(http.MaxBytesReader(w, r.Body, 40<<10))
	if err != nil {
		fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	properties, err := normalizeCustomProperties(input.Properties)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	raw, token, err := s.customPropertiesValue(r.Context(), repo.ID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to read custom properties")
		return
	}
	current, err := customPropertiesSnapshot(raw)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to read custom properties")
		return
	}
	if input.Revision != current.Revision {
		fail(w, r, http.StatusConflict, "custom properties changed; reload before saving")
		return
	}
	next, err := json.Marshal(properties)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to encode custom properties")
		return
	}
	if string(next) == raw || (raw == "" && len(properties) == 0) {
		writeJSON(w, http.StatusOK, current)
		return
	}
	// Recheck the administrator's real repository grant under the same SQL
	// statement as the compare-and-replace. Metadata (unlike code) is editable
	// by administrators on archived repositories, as in General settings.
	snapshot, err := customPropertiesSnapshot(string(next))
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to encode custom properties")
		return
	}
	result := s.orm.WithContext(r.Context()).Exec(`
		UPDATE repositories SET custom_properties = ?, custom_properties_revision = ?
		WHERE id = ? AND provisioning_state = 'active' AND COALESCE(custom_properties_revision, '') = ?
			AND (owner_id = ?
				OR EXISTS (SELECT 1 FROM repository_collaborators c WHERE c.repository_id = repositories.id
					AND c.user_id = ? AND c.role = 'admin')
				OR EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
					WHERE p.id = repositories.project_id AND m.user_id = ? AND m.role IN ('owner','maintainer')))
	`, string(next), snapshot.Revision, repo.ID, token, callerID, callerID, callerID)
	if result.Error != nil {
		fail(w, r, http.StatusInternalServerError, "unable to save custom properties")
		return
	}
	if result.RowsAffected != 1 {
		fail(w, r, http.StatusConflict, "repository access or custom properties changed; reload before saving")
		return
	}
	s.audit(r.Context(), callerID, repo.ID, "update_custom_properties")
	writeJSON(w, http.StatusOK, snapshot)
}
