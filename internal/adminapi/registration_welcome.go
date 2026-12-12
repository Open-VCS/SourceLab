package adminapi

import (
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/instance"
)

const RegistrationWelcomePath = "/api/v1/instance/registration-welcome"

func (s *server) getRegistrationWelcome(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	settings, err := instance.Policy(r.Context(), s.orm, s.opts.Configuration)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not read instance registration policy")
		return
	}
	result := struct {
		Markdown string `json:"markdown"`
	}{}
	if settings.AllowPublicRegistration || settings.AllowInvitationRegistration {
		result.Markdown = s.opts.Configuration.RegistrationWelcome()
	}
	writeJSON(w, http.StatusOK, result)
}
