package adminapi

import (
	"net/http"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/issuelabel"
	"github.com/google/uuid"
)

func TestAdminDefaultLabelsLifecycle(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("catalog-admin", "admin@example.test", "correct-horse-battery-staple")
	member := env.register("catalog-member", "member@example.test", "correct-horse-battery-staple")
	label := issuelabel.Definition{Name: "  Bug  ", Color: "#AABBCC", Description: "Something is broken"}
	method := []struct {
		verb, path string
		body       any
	}{
		{http.MethodGet, defaultLabelsRoute, nil},
		{http.MethodPost, defaultLabelsRoute, label},
		{http.MethodPut, defaultLabelsRoute + "/" + uuid.NewString(), label},
		{http.MethodDelete, defaultLabelsRoute + "/" + uuid.NewString(), nil},
	}
	for _, m := range method {
		if r := env.request(m.verb, m.path, member, m.body); r.Code != http.StatusForbidden {
			t.Fatalf("member %s label returned %d: %s", m.verb, r.Code, r.Body)
		}
		if r := env.request(m.verb, m.path, testClient{}, m.body); r.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s label returned %d: %s", m.verb, r.Code, r.Body)
		}
	}
	check := func(verb, path string, body any, want int) defaultLabelResponse {
		t.Helper()
		res := env.request(verb, path, admin, body)
		if res.Code != want || res.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s returned %d: %s", verb, path, res.Code, res.Body)
		}
		if want == http.StatusOK || want == http.StatusCreated {
			return decodeJSONBody[defaultLabelResponse](t, res)
		}
		return defaultLabelResponse{}
	}
	check(http.MethodPost, defaultLabelsRoute, issuelabel.Definition{Name: "Bad", Color: "red"}, http.StatusUnprocessableEntity)
	created := check(http.MethodPost, defaultLabelsRoute, label, http.StatusCreated)
	if created.Name != "Bug" || created.Color != "#aabbcc" || created.Description != label.Description || !isUUID(created.ID) {
		t.Fatalf("wrong normalized label: %+v", created)
	}
	check(http.MethodPost, defaultLabelsRoute, issuelabel.Definition{Name: "bug", Color: "#ffffff"}, http.StatusConflict)
	path := defaultLabelsRoute + "/" + created.ID
	updated := check(http.MethodPut, path, issuelabel.Definition{Name: "Defect", Color: "#123456", Description: ""}, http.StatusOK)
	if updated.ID != created.ID || updated.Name != "Defect" || updated.Color != "#123456" || updated.Description != "" {
		t.Fatalf("wrong updated label: %+v", updated)
	}
	list := env.request(http.MethodGet, defaultLabelsRoute, admin, nil)
	if got := decodeJSONBody[[]defaultLabelResponse](t, list); len(got) != 1 || got[0] != updated {
		t.Fatalf("wrong persisted catalogue: %+v", got)
	}
	check(http.MethodDelete, path, nil, http.StatusNoContent)
	check(http.MethodDelete, path, nil, http.StatusNotFound)
	if got := env.request(http.MethodGet, defaultLabelsRoute, admin, nil); got.Code != 200 || got.Body.String() != "[]\n" {
		t.Fatalf("catalogue not empty: %d %s", got.Code, got.Body)
	}
}
