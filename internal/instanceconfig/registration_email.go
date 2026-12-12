package instanceconfig

import (
	"errors"
	"regexp"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/accountnamespace"
)

const (
	RegistrationEmailAllowDomainsKey = "authentication.registration_email_allow_domains"
	RegistrationEmailBlockDomainsKey = "authentication.registration_email_block_domains"
	RegistrationEmailPatternKey      = "authentication.registration_email_pattern"
)

var registrationEmailSettings = []Setting{
	{
		Key: RegistrationEmailAllowDomainsKey, Label: "Allowed registration email domains",
		Description: "Allow public and invitation registrations only from these exact email domains. Empty allows every domain not otherwise blocked. Existing accounts and administrator-created accounts are unaffected.",
		Constraints: "Up to 128 complete domains such as example.com. Case-insensitive; no wildcards, addresses or URLs. Subdomains must be listed separately.",
		Default:     []string{}, Env: []string{"VERSIONLAB_REGISTRATION_EMAIL_ALLOW_DOMAINS"}, Editable: true, Validate: validateRegistrationDomains,
	},
	{
		Key: RegistrationEmailBlockDomainsKey, Label: "Blocked registration email domains",
		Description: "Reject public and invitation registrations from these exact email domains, even if a domain also appears on the allow list. Empty blocks no domains.",
		Constraints: "Up to 128 complete domains such as example.com. Case-insensitive; no wildcards, addresses or URLs. Subdomains must be listed separately.",
		Default:     []string{}, Env: []string{"VERSIONLAB_REGISTRATION_EMAIL_BLOCK_DOMAINS"}, Editable: true, Validate: validateRegistrationDomains,
	},
	{
		Key: RegistrationEmailPatternKey, Label: "Registration email pattern",
		Description: "Require the entire normalized email address to match this pattern on public and invitation registration. The domain rules still apply. Empty disables pattern matching.",
		Constraints: "Go regular expression (RE2), at most 512 UTF-8 bytes. Matching uses the full lowercase address. Backreferences and lookaround are not supported.",
		Default:     "", Env: []string{"VERSIONLAB_REGISTRATION_EMAIL_PATTERN"}, Editable: true, Validate: validateRegistrationPattern,
	},
}

func validateRegistrationDomains(value any) error {
	domains := value.([]string)
	if len(domains) > 128 {
		return errors.New("enter no more than 128 email domains")
	}
	for _, domain := range domains {
		if !accountnamespace.ValidLoginEmail("a@" + normalizeRegistrationText(domain)) {
			return errors.New("enter complete email domains without wildcards, addresses or URLs")
		}
	}
	return nil
}

func validateRegistrationPattern(value any) error {
	pattern := value.(string)
	if len(pattern) > 512 {
		return errors.New("the registration email pattern must be at most 512 UTF-8 bytes")
	}
	if pattern != "" {
		// Require a valid standalone expression before placing it inside
		// the anchored group; an unmatched group delimiter must not escape it.
		if _, err := regexp.Compile(pattern); err != nil {
			return errors.New("enter a valid Go (RE2) regular expression")
		}
	}
	return nil
}

func registrationPattern(expression string) (*regexp.Regexp, error) {
	// Absolute anchors enforce a full address match even if the supplied
	// expression includes alternatives or multiline mode.
	return regexp.Compile(`\A(?:` + expression + `)\z`)
}

func normalizeRegistrationText(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// AllowsRegistrationEmail checks the latest complete live policy without
// locking the configuration writer, including when called in a transaction.
func (m *Manager) AllowsRegistrationEmail(address string) bool {
	if m == nil {
		return true
	}
	snapshot := m.live.Load()
	if snapshot == nil {
		return true
	}
	allowed, _ := (*snapshot)[RegistrationEmailAllowDomainsKey].([]string)
	blocked, _ := (*snapshot)[RegistrationEmailBlockDomainsKey].([]string)
	pattern, _ := (*snapshot)[RegistrationEmailPatternKey].(string)
	if len(allowed) == 0 && len(blocked) == 0 && pattern == "" {
		return true
	}

	address = normalizeRegistrationText(address)
	if !accountnamespace.ValidLoginEmail(address) {
		return false
	}
	_, domain, _ := strings.Cut(address, "@")
	if containsRegistrationDomain(blocked, domain) || (len(allowed) > 0 && !containsRegistrationDomain(allowed, domain)) {
		return false
	}
	if pattern == "" {
		return true
	}
	match, err := registrationPattern(pattern)
	return err == nil && match.MatchString(address)
}

func containsRegistrationDomain(domains []string, wanted string) bool {
	for _, domain := range domains {
		if normalizeRegistrationText(domain) == wanted {
			return true
		}
	}
	return false
}
