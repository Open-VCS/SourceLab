package authapi

import (
	"encoding/json"
	"io"
	"net/http"
)

type appearance struct {
	Theme  string `json:"theme"`
	Scheme string `json:"scheme"`
	Motion string `json:"motion"`
}

func parseAppearance(raw string) *appearance {
	var prefs appearance
	if raw == "" || json.Unmarshal([]byte(raw), &prefs) != nil {
		return nil
	}
	return &prefs
}

func (s *server) saveAppearance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := s.userID(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var prefs *appearance
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&prefs) != nil || dec.Decode(new(any)) != io.EOF || prefs == nil ||
		!s.instanceManager.PermitsAppearance(prefs.Theme, prefs.Scheme, prefs.Motion) {
		WriteError(w, newError(http.StatusUnprocessableEntity, "Choose an appearance allowed by this instance."))
		return
	}
	data, err := json.Marshal(prefs)
	if err != nil {
		WriteError(w, errInternal(err))
		return
	}
	if err := s.orm.WithContext(r.Context()).Table("users").Where("id = ?", id).UpdateColumn("appearance", string(data)).Error; err != nil {
		WriteError(w, errInternal(err))
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}
