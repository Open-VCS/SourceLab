package instanceconfig

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	WebPolicyRequiredKey   = "authentication.require_web_policy_acceptance"
	WebPolicyMarkdownKey   = "authentication.web_policy_markdown"
	maxPublicMarkdownBytes = 16 << 10
)

func webPolicySettings() []Setting {
	return []Setting{
		{Key: WebPolicyRequiredKey, Label: "Require acceptance of terms and privacy policy", Description: "Require every browser user to explicitly accept the current document before using VersionLab. Native Lore and scoped machine credentials are unchanged.", Default: false, Editable: true, Env: []string{"VERSIONLAB_REQUIRE_WEB_POLICY_ACCEPTANCE"}},
		{Key: WebPolicyMarkdownKey, Label: "Terms of Service and Privacy Policy", Description: "Public Markdown document supplied by the operator. Saving a different document requires users to accept it again when enforcement is enabled.", Constraints: "Up to 16 KiB of valid UTF-8 Markdown. Required when enforcement is enabled.", Default: "", Editable: true, Validate: validatePublicMarkdown},
	}
}

func validatePublicMarkdown(value any) error {
	document := value.(string)
	if len(document) > maxPublicMarkdownBytes || !utf8.ValidString(document) || strings.ContainsRune(document, 0) {
		return errors.New("enter valid UTF-8 Markdown up to 16 KiB")
	}
	return nil
}

func validateWebPolicySelection(selected map[string]any) error {
	required, _ := selected[WebPolicyRequiredKey].(bool)
	markdown, _ := selected[WebPolicyMarkdownKey].(string)
	if required && strings.TrimSpace(markdown) == "" {
		return invalid("add a Terms of Service and Privacy Policy document before requiring acceptance")
	}
	return nil
}

// WebPolicy carries the document and its version from the same live snapshot.
type WebPolicy struct {
	Required bool
	Markdown string
	Revision string
}

func (m *Manager) WebPolicy() WebPolicy {
	if m == nil {
		return WebPolicy{}
	}
	snapshot := m.live.Load()
	if snapshot == nil {
		return WebPolicy{}
	}
	required, _ := (*snapshot)[WebPolicyRequiredKey].(bool)
	markdown, _ := (*snapshot)[WebPolicyMarkdownKey].(string)
	if strings.TrimSpace(markdown) == "" {
		return WebPolicy{}
	}
	sum := sha256.Sum256([]byte(markdown))
	return WebPolicy{Required: required, Markdown: markdown, Revision: hex.EncodeToString(sum[:])}
}
