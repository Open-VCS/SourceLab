package repoapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/organisationprofile"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestPersonalProfileIsOptInAndUsesSeparatePublicProjection(t *testing.T) {
	db := newTestDB(t)
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := orm.AutoMigrate(&store.PersonalProfile{}); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	publicID, _ := insertActiveRepository(t, db, seed, "public")
	privateID, _ := insertActiveRepository(t, db, seed, "private")
	specialID, _ := insertActiveRepository(t, db, seed, "public")
	pendingID, _ := insertActiveRepository(t, db, seed, "public")
	otherSeed := seed
	otherSeed.OwnerID = seed.OutsiderID
	otherID, _ := insertActiveRepository(t, db, otherSeed, "public")
	apply := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	apply("UPDATE repositories SET slug=? WHERE id=?", organisationprofile.PublicRepository, specialID)
	apply("UPDATE repositories SET provisioning_state='pending' WHERE id=?", pendingID)
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, &fakeCLI{}, Options{Root: t.TempDir()})
	const own = "/api/v1/user/profile"
	const named = "/api/v1/users/owner/profile"
	hit := func(method, path, user string, body any, want int) string {
		t.Helper()
		got := request(t, mux, method, path, user, body)
		if got.Code != want || !strings.Contains(got.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s %s as %q got %d want %d: %s", method, path, user, got.Code, want, got.Body.String())
		}
		return got.Body.String()
	}
	hit("GET", own, "", nil, 401)
	hit("PUT", own, "", map[string]bool{"published": true}, 401)
	hit("GET", named, "", nil, 404)
	hit("GET", named, seed.OwnerID, nil, 404)
	hit("GET", "/api/v1/users/no-such-account/profile", "", nil, 404)
	draft := hit("GET", own, seed.OwnerID, nil, 200)
	for _, token := range []string{publicID, privateID, `"published":false`, `"joined":`} {
		if !strings.Contains(draft, token) {
			t.Fatalf("owner view omitted %s: %s", token, draft)
		}
	}
	for _, token := range []string{specialID, pendingID, otherID, "owner@example.com", "lore_remote"} {
		if strings.Contains(draft, token) {
			t.Fatalf("owner view included %s: %s", token, draft)
		}
	}
	hit("PUT", own, seed.OutsiderID, map[string]any{"username": "owner", "published": true}, 400)
	hit("PUT", own, seed.OwnerID, profileContent{Readme: strings.Repeat("X", (16<<10)+1)}, 422)
	content := profileContent{DisplayName: " River Studio ", Bio: "Game tools", Readme: "**Hello**", Published: true}
	hit("PUT", own, seed.OwnerID, content, 200)
	for _, user := range []string{"", seed.OutsiderID, seed.OwnerID} {
		visible := hit("GET", named, user, nil, 200)
		for _, token := range []string{publicID, "River Studio", "Game tools", "**Hello**"} {
			if !strings.Contains(visible, token) {
				t.Fatalf("named view omitted %s: %s", token, visible)
			}
		}
		for _, token := range []string{privateID, specialID, pendingID, otherID, "owner@example.com", "lore_remote", `"joined":`} {
			if strings.Contains(visible, token) {
				t.Fatalf("named view leaked %s: %s", token, visible)
			}
		}
	}
	apply("UPDATE repositories SET visibility='private' WHERE id=?", publicID)
	if got := hit("GET", named, "", nil, 200); strings.Contains(got, publicID) {
		t.Fatal("named view showed a repository after making it private")
	}
	apply("UPDATE users SET suspended=TRUE WHERE id=?", seed.OwnerID)
	hit("GET", named, "", nil, 404)
	apply("UPDATE users SET suspended=FALSE WHERE id=?", seed.OwnerID)
	content.Published = false
	hit("PUT", own, seed.OwnerID, content, 200)
	hit("GET", named, "", nil, 404)
	if got := hit("GET", own, seed.OwnerID, nil, 200); !strings.Contains(got, "**Hello**") {
		t.Fatal("making profile private erased the draft")
	}
}
