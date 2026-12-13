package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

type configurationUpdate struct {
	Revision string                     `json:"revision"`
	Changes  map[string]json.RawMessage `json:"changes"`
}

func readConfigurationUpdate(w http.ResponseWriter, r *http.Request) (configurationUpdate, bool) {
	var body configurationUpdate
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid configuration request")
		return body, false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF || body.Revision == "" || body.Changes == nil {
		writeError(w, http.StatusBadRequest, "configuration revision and changes are required")
		return body, false
	}
	return body, true
}

func (s *server) getConfiguration(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.opts.Configuration == nil {
		writeError(w, http.StatusServiceUnavailable, "persistent configuration is not available")
		return
	}
	writeJSON(w, http.StatusOK, s.opts.Configuration.Snapshot())
}

func (s *server) updateConfiguration(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.opts.Configuration == nil {
		writeError(w, http.StatusServiceUnavailable, "persistent configuration is not available")
		return
	}
	body, ok := readConfigurationUpdate(w, r)
	if !ok {
		return
	}
	result, err := s.updateConfigurationAudited(r.Context(), actor, body.Revision, body.Changes, "configuration_api")
	if err != nil {
		writeConfigurationError(w, err)
		return
	}
	log.Printf("sourcelab: instance_admin_audit actor=%s action=update_configuration settings=%d", actor, len(body.Changes))
	writeJSON(w, http.StatusOK, result)
}

func writeConfigurationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errConfigurationAuditUnavailable):
		writeError(w, http.StatusServiceUnavailable, "configuration was not saved because the audit log is unavailable; check database health and retry")
	case errors.Is(err, instanceconfig.ErrConflict):
		writeError(w, http.StatusConflict, "configuration changed; reload the settings page or reload SourceLab's configuration before retrying")
	case errors.Is(err, instanceconfig.ErrInvalid):
		// Engine validation diagnostics name keys and rules, never values.
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		// Filesystem errors can contain operator-only paths. Do not reflect
		// them or any caller-supplied configuration into the response/log.
		log.Print("sourcelab: unable to persist instance configuration")
		writeError(w, http.StatusInternalServerError, "unable to persist configuration; check the configuration directory and file permissions")
	}
}

func (s *server) getPublicInstance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	settings, err := instance.Policy(r.Context(), s.orm, s.opts.Configuration)
	if err != nil {
		writeInternal(w, err)
		return
	}
	policy := s.opts.Configuration.WebPolicy()
	readOnly := s.opts.Configuration.ReadOnlyMode()
	mode, markdown := s.opts.Configuration.PublicLanding(settings.RequireAuthentication || policy.Required)
	writeJSON(w, http.StatusOK, struct {
		ColorScheme                  string                       `json:"color_scheme,omitempty"`
		Motion                       *instanceconfig.Motion       `json:"motion,omitempty"`
		Themes                       *instanceconfig.ThemeCatalog `json:"themes,omitempty"`
		LandingMode                  string                       `json:"landing_mode"`
		LandingMarkdown              string                       `json:"landing_markdown,omitempty"`
		Name                         string                       `json:"name"`
		MinimumPasswordLength        int64                        `json:"minimum_password_length"`
		AllowPublicRegistration      bool                         `json:"allow_public_registration"`
		AllowInvitationRegistration  bool                         `json:"allow_invitation_registration"`
		DefaultRepositoryVisibility  string                       `json:"default_repository_visibility"`
		IconURL                      string                       `json:"icon_url,omitempty"`
		AllowUserPublicVisibility    bool                         `json:"allow_user_public_visibility"`
		AllowUserRepositoryCreation  bool                         `json:"allow_user_repository_creation"`
		AllowUserAccessGroupCreation bool                         `json:"allow_user_access_group_creation"`
		AllowUserTeamCreation        bool                         `json:"allow_user_team_creation"`
		ReadOnly                     bool                         `json:"read_only,omitempty"`
		WebPolicyRequired            bool                         `json:"web_policy_required,omitempty"`
		WebPolicyPublished           bool                         `json:"web_policy_published,omitempty"`
	}{s.opts.Configuration.PublicScheme(), s.opts.Configuration.PublicMotion(), s.opts.Configuration.PublicThemes(), mode, markdown, settings.InstanceName, s.opts.Configuration.MinimumPasswordLength(), !readOnly && settings.AllowPublicRegistration, !readOnly && settings.AllowInvitationRegistration,
		settings.DefaultRepositoryVisibility, iconURL(s.configuredIcon()),
		!readOnly && instance.CreationOpenToUsers(s.opts.Configuration, instanceconfig.AllowUserPublicVisibilityKey),
		!readOnly && instance.CreationOpenToUsers(s.opts.Configuration, instanceconfig.AllowUserRepositoryCreationKey),
		!readOnly && instance.CreationOpenToUsers(s.opts.Configuration, instanceconfig.AllowUserAccessGroupCreationKey),
		!readOnly && instance.CreationOpenToUsers(s.opts.Configuration, instanceconfig.AllowUserTeamCreationKey), readOnly, policy.Required, policy.Revision != ""})
}

func (body updateSettingsRequest) configurationChanges() map[string]json.RawMessage {
	changes := make(map[string]json.RawMessage, 4)
	if body.InstanceName != nil {
		changes[instance.ConfigInstanceName], _ = json.Marshal(*body.InstanceName)
	}
	if body.AllowPublicRegistration != nil {
		changes[instance.ConfigPublicRegistration], _ = json.Marshal(*body.AllowPublicRegistration)
	}
	if body.RequireAuthentication != nil {
		changes[instance.ConfigAuthenticationRequired], _ = json.Marshal(*body.RequireAuthentication)
	}
	if body.DefaultRepositoryVisibility != nil {
		changes[instance.ConfigRepositoryVisibility], _ = json.Marshal(*body.DefaultRepositoryVisibility)
	}
	return changes
}
