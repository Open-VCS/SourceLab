package authapi

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

var formerUsernameFormat = regexp.MustCompile(`^[!-~]+$`)

var usernameFormat = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func validNewUsername(name string) bool {
	return len(name) >= 2 && len(name) <= 39 && usernameFormat.MatchString(name)
}

func reservedUsername(name string) bool {
	switch name {
	case "admin", "api", "assets", "dashboard", "device", "explore", "health", "ready", "register", "repositories", "search", "sign-in", "users":
		return true
	}
	return false
}

func renameAdminUsername(tx *gorm.DB, target, former, next string) error {
	// Both the current and old routes must have a single stable owner. Do not
	// repoint historically ambiguous identifiers on installations that contain them.
	if key := accountnamespace.AliasKey(former); len(key) > 255 || !formerUsernameFormat.MatchString(key) || strings.ContainsAny(key, "/\\") {
		return newError(http.StatusConflict, "The former username cannot be reserved safely.")
	}
	for _, name := range []string{former, next} {
		if err := store.CheckAccountIdentifierWrite(tx, target, accountnamespace.AliasKey(name), ""); err != nil {
			if errors.Is(err, store.ErrAccountIdentifierTaken) {
				return newError(http.StatusConflict, "A current or former account already uses that identifier.")
			}
			return err
		}
	}
	var organisation struct{ ID string }
	if err := tx.Table("organisations").Select("id").Where("LOWER(slug) = ?", next).Take(&organisation).Error; err == nil {
		return newError(http.StatusConflict, "That username is already used by an organisation.")
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err := store.RememberUsernameAlias(tx, former, target); err != nil {
		return err
	}
	return tx.Model(&userRow{}).Where("id = ?", target).Update("username", next).Error
}
