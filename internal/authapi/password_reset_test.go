package authapi

import (
	"context"
	"errors"
	"testing"
)

func TestResetPasswordByUsernameCaseInsensitive(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	oldHash, err := hashPassword("old-password")
	if err != nil {
		t.Fatalf("hash old password: %v", err)
	}
	user, err := s.createUser(ctx, "Alice", "alice@example.com", oldHash)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if _, _, err := s.startSession(ctx, user.id); err != nil {
		t.Fatalf("create session: %v", err)
	}

	target, err := ResetPassword(ctx, s.db, "  ALICE  ", "new-password", nil)
	if err != nil {
		t.Fatalf("reset password: %v", err)
	}
	if target.ID != user.id || target.Username != "Alice" || target.Email != "alice@example.com" {
		t.Fatalf("target = %+v, want %+v", target, user)
	}

	var row userRow
	if err := s.orm.Where("id = ?", user.id).Take(&row).Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if ok, err := verifyPassword("new-password", row.PasswordHash); err != nil || !ok {
		t.Fatalf("new password does not verify: ok=%t err=%v", ok, err)
	}
	if ok, err := verifyPassword("old-password", row.PasswordHash); err != nil || ok {
		t.Fatalf("old password still verifies: ok=%t err=%v", ok, err)
	}
	if row.PasswordHash == oldHash {
		t.Fatal("password hash was not replaced")
	}

	var sessions int64
	if err := s.orm.Model(&sessionRow{}).Where("user_id = ?", user.id).Count(&sessions).Error; err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessions != 0 {
		t.Fatalf("sessions after reset = %d, want 0", sessions)
	}
}

func TestResetPasswordByEmailCaseInsensitive(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	hash, err := hashPassword("old-password")
	if err != nil {
		t.Fatalf("hash old password: %v", err)
	}
	user, err := s.createUser(ctx, "bob", "Bob@Example.com", hash)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	target, err := ResetPassword(ctx, s.db, "bob@example.COM", "replacement-password", nil)
	if err != nil {
		t.Fatalf("reset password: %v", err)
	}
	if target.ID != user.id {
		t.Fatalf("target id = %q, want %q", target.ID, user.id)
	}

	var row userRow
	if err := s.orm.Where("id = ?", user.id).Take(&row).Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if ok, err := verifyPassword("replacement-password", row.PasswordHash); err != nil || !ok {
		t.Fatalf("replacement password does not verify: ok=%t err=%v", ok, err)
	}
}

func TestResetPasswordRefusesMissingAccount(t *testing.T) {
	s := newTestServer(t)
	if _, err := ResetPassword(context.Background(), s.db, "nobody@example.com", "replacement-password", nil); !errors.Is(err, ErrPasswordResetUserNotFound) {
		t.Fatalf("error = %v, want %v", err, ErrPasswordResetUserNotFound)
	}
}

func TestResetPasswordRefusesAmbiguousIdentifier(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	hash, err := hashPassword("old-password")
	if err != nil {
		t.Fatalf("hash old password: %v", err)
	}
	first, err := s.createUser(ctx, "bob", "first@example.com", hash)
	if err != nil {
		t.Fatalf("create first user: %v", err)
	}
	if _, err := s.createUser(ctx, "Bob", "second@example.com", hash); err != nil {
		t.Fatalf("create second user: %v", err)
	}

	if _, err := ResetPassword(ctx, s.db, "BOB", "replacement-password", nil); !errors.Is(err, ErrPasswordResetAmbiguous) {
		t.Fatalf("error = %v, want %v", err, ErrPasswordResetAmbiguous)
	}
	var row userRow
	if err := s.orm.Where("id = ?", first.id).Take(&row).Error; err != nil {
		t.Fatalf("reload first user: %v", err)
	}
	if row.PasswordHash != hash {
		t.Fatal("ambiguous lookup changed a password")
	}
}

func TestResetPasswordRefusesEmptyPassword(t *testing.T) {
	s := newTestServer(t)
	if _, err := ResetPassword(context.Background(), s.db, "alice", "", nil); !errors.Is(err, ErrPasswordResetEmptyPassword) {
		t.Fatalf("error = %v, want %v", err, ErrPasswordResetEmptyPassword)
	}
}
