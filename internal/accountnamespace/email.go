package accountnamespace

import (
	"net/mail"
	"regexp"
	"strings"
)

// VersionLab's login is case-insensitive. Accept an address only (not display
// names, comments, quoted local parts or internationalized mailbox syntax).
// Keep this equivalent to the browser account schema's email grammar.
var loginAddress = regexp.MustCompile(`^[a-z0-9_'+-]+(?:[.][a-z0-9_'+-]+)*@(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?[.])+[a-z]{2,63}$`)

func ValidLoginEmail(value string) bool {
	local, domain, found := strings.Cut(value, "@")
	if !found || strings.HasSuffix(local, "'") || len(local) > 64 || len(value) > 254 || !loginAddress.MatchString(value) {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) > 63 {
			return false
		}
	}
	address, err := mail.ParseAddress(value)
	return err == nil && address.Address == value && address.Name == ""
}
