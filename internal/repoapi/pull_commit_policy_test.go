package repoapi

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestCommitPolicyRechecksLiveConfigurationAtAdmission(t *testing.T) {
	for _, test := range []struct {
		name        string
		observation verifiedPullCommitCount
		current     int64
		message     string
	}{
		{"disabled remains disabled", verifiedPullCommitCount{}, 0, ""},
		{"enabled since unverified observation", verifiedPullCommitCount{}, 1, "limit changed"},
		{"limit raised", verifiedPullCommitCount{true, 2}, 3, ""},
		{"limit lowered", verifiedPullCommitCount{true, 2}, 1, "source-only commits"},
		{"exact equality", verifiedPullCommitCount{true, 2}, 2, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := test.observation.permit(test.current)
			if test.message == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var response *apiError
			if !errors.As(err, &response) || response.status != http.StatusConflict || !strings.Contains(response.Error(), test.message) {
				t.Fatalf("unexpected policy response: %v", err)
			}
		})
	}
}
