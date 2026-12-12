package workqueue_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/workqueue"
)

func TestInlineReviewCreationValidatesBothRoutes(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "owner")
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	execute(t, db, "UPDATE pull_requests SET base_revision=?, head_revision=? WHERE id='pr'", base, head)
	verified := 0
	workqueue.RegisterReviewThreads(mux, db, func(*http.Request) (string, error) { return "owner", nil },
		func(_ context.Context, user, repo, b, h string, anchor workqueue.ReviewAnchor) (bool, error) {
			verified++
			if user != "owner" || repo != "repo" || b != base || h != head ||
				anchor.Side != "head" || anchor.Start != 5 || anchor.End != 7 {
				t.Fatalf("wrong verification target: %s %s %s %s %+v", user, repo, b, h, anchor)
			}
			switch anchor.Path {
			case "unavailable.txt":
				return false, errors.New("fixture diff unavailable")
			case "visible.txt":
				return true, nil
			default:
				return false, nil
			}
		}, nil)
	input := func(pin, path, body string) string {
		t.Helper()
		data, err := json.Marshal(map[string]any{
			"base_revision": base, "head_revision": pin, "body": body,
			"anchor": workqueue.ReviewAnchor{Path: path, Side: "head", Start: 5, End: 7},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	const invalidBody = "enter a review comment of up to 16 KiB"
	cases := []struct {
		name, request, response string
		status, verifications   int
	}{
		{"unknown field", `{"unexpected":true}`, "invalid review discussion input", 400, 0},
		{"trailing object", input(head, "visible.txt", "old") + "{}", "invalid review discussion input", 400, 0},
		{"blank body before stale pin", input("", "visible.txt", " \n "), invalidBody, 422, 0},
		{"oversized body", input(head, "visible.txt", strings.Repeat("a", 16<<10+1)), invalidBody, 422, 0},
		{"missing revision", input("", "visible.txt", "review"), "the pull request revisions changed; reopen the diff", 409, 0},
		{"stale revision", input(base, "visible.txt", "review"), "the pull request revisions changed; reopen the diff", 409, 0},
		{"verification unavailable", input(head, "unavailable.txt", "review"), "could not verify the pinned Lore diff; reopen the diff and retry", 409, 1},
		{"anchor outside diff", input(head, "absent.txt", "review"), "select a visible line or range on one side of the diff", 422, 1},
		{"trimmed accepted comment", input(head, "visible.txt", "  **Review** \n"), "**Review**", 201, 1},
	}
	for _, route := range []string{"review-drafts", "review-threads"} {
		t.Run(route, func(t *testing.T) {
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					before := verified
					req := httptest.NewRequest(http.MethodPost, "/api/v1/user/work/pulls/pr/"+route, strings.NewReader(c.request))
					rec := httptest.NewRecorder()
					mux.ServeHTTP(rec, req)
					if rec.Code != c.status || rec.Header().Get("Cache-Control") != "private, no-store" {
						t.Fatalf("response = %d (%s), want %d and no-store", rec.Code, rec.Body, c.status)
					}
					var response struct{ Error, Body string }
					if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
						t.Fatal(err)
					}
					got := response.Error
					if c.status == http.StatusCreated {
						got = response.Body
					}
					if got != c.response || verified-before != c.verifications {
						t.Fatalf("response = %q, verifications = %d; want %q, %d", got, verified-before, c.response, c.verifications)
					}
				})
			}
		})
	}
}
