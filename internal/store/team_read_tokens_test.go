package store

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestTeamReadTokenCleanupDoesNotAffectOtherBoundGrants(t *testing.T) {
	db, err := OpenGORM(t.Context(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer mustSQLDB(t, db).Close()
	if err := db.AutoMigrate(&TeamReadToken{}, &TeamReadGrant{}); err != nil {
		t.Fatal(err)
	}
	team, sibling, repo := uuid.NewString(), uuid.NewString(), uuid.NewString()
	a := TeamReadToken{ID: uuid.NewString(), TeamID: team, UserID: uuid.NewString(), MembershipID: uuid.NewString(), Name: "report", Digest: "not-a-credential"}
	b := TeamReadToken{ID: uuid.NewString(), TeamID: team, UserID: uuid.NewString(), MembershipID: uuid.NewString(), Name: "report", Digest: "not-a-credential"}
	c := TeamReadToken{ID: uuid.NewString(), TeamID: sibling, UserID: uuid.NewString(), MembershipID: uuid.NewString(), Name: "report", Digest: "not-a-credential"}
	for _, rec := range []TeamReadToken{a, b, c} {
		if err := db.Create(&rec).Error; err != nil {
			t.Fatal(err)
		}
		grant := TeamReadGrant{TokenID: rec.ID, RepositoryID: repo, ProjectID: uuid.NewString(), NativeID: "native"}
		if err := db.Create(&grant).Error; err != nil {
			t.Fatal(err)
		}
	}
	check := func(tokens, grants int64) {
		t.Helper()
		for _, pair := range []struct {
			model any
			want  int64
		}{{&TeamReadToken{}, tokens}, {&TeamReadGrant{}, grants}} {
			var count int64
			if err := db.Model(pair.model).Count(&count).Error; err != nil || count != pair.want {
				t.Fatalf("%T count=%d, want %d, err=%v", pair.model, count, pair.want, err)
			}
		}
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		return DeleteTeamReadTokenHistory(tx, team, []string{a.ID, c.ID})
	}); err != nil {
		t.Fatal(err)
	}
	check(2, 2)
	if err := RevokeTeamReadTokensForMembership(db, b.MembershipID, time.Unix(123, 0)); err != nil {
		t.Fatal(err)
	}
	var live TeamReadToken
	if err := db.Where("id=?", b.ID).Take(&live).Error; err != nil || live.RevokedAt != 123 {
		t.Fatalf("revocation missing: %v", err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return DeleteTeamReadTokensForTeam(tx, team) }); err != nil {
		t.Fatal(err)
	}
	check(1, 1)
	if err := db.Transaction(func(tx *gorm.DB) error { return DeleteTeamReadTokensForUser(tx, c.UserID) }); err != nil {
		t.Fatal(err)
	}
	check(0, 0)
}
