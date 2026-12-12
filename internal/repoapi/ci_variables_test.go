package repoapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/civariable"
)

func TestCIVariableAdministrationAccessAndHiddenMutation(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.ciVariableVault = civariable.NewVault([]byte("disposable-test-material"))
	f.s.registerCIVariables(f.mux)
	f.exec(t, "UPDATE repositories SET visibility=? WHERE id=?", "public", f.repoID)
	endpoint := "/api/v1/repos/" + f.repoID + "/ci-variables"
	const marker = "private-disposable-variable"
	fields := map[string]any{"visibility": "masked_and_hidden", "kind": "variable", "protected": true, "expand": false, "value": marker}
	f.request(t, http.MethodGet, endpoint, "", nil, http.StatusUnauthorized)
	f.request(t, http.MethodPut, endpoint+"/SECRET", f.seed.OutsiderID, fields, http.StatusForbidden)
	for _, response := range []string{
		f.request(t, http.MethodPut, endpoint+"/SECRET", f.seed.OwnerID, fields, http.StatusOK),
		f.request(t, http.MethodGet, endpoint, f.seed.OwnerID, nil, http.StatusOK),
	} {
		if strings.Contains(response, marker) || strings.Contains(response, `"value"`) {
			t.Fatal("hidden variable leaked after save")
		}
	}
	var persisted civariable.Record
	if err := f.orm.Where("repository_id=? AND variable_name=?", f.repoID, "SECRET").Take(&persisted).Error; err != nil ||
		persisted.Ciphertext == "" || strings.Contains(persisted.Ciphertext, marker) {
		t.Fatal("plaintext was retained in the variable table or persistence failed")
	}
	delete(fields, "value")
	fields["visibility"] = "visible"
	f.request(t, http.MethodPut, endpoint+"/SECRET", f.seed.OwnerID, fields, http.StatusConflict)
	fields["visibility"], fields["expand"], fields["value"] = "masked_and_hidden", true, "$SECRET"
	f.request(t, http.MethodPut, endpoint+"/DERIVED", f.seed.OwnerID, fields, http.StatusOK)
	f.request(t, http.MethodDelete, endpoint+"/SECRET", f.seed.OwnerID, nil, http.StatusUnprocessableEntity)
	f.request(t, http.MethodDelete, endpoint+"/DERIVED", f.seed.OwnerID, nil, http.StatusNoContent)
	f.request(t, http.MethodDelete, endpoint+"/SECRET", f.seed.OwnerID, nil, http.StatusNoContent)
}
