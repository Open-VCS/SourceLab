package instanceconfig

import "strings"

// PublicLanding reads a single live revision so unpublished drafts cannot
// leak across a simultaneous mode and content change.
func (m *Manager) PublicLanding(restricted bool) (string, string) {
	if !restricted && m != nil {
		if values := m.live.Load(); values != nil {
			mode, _ := (*values)[LandingModeKey].(string)
			switch mode {
			case "custom_markdown":
				body, _ := (*values)[LandingMarkdownKey].(string)
				if strings.TrimSpace(body) != "" {
					return mode, body
				}
			case "product_showcase", "explore_repositories":
				return mode, ""
			}
		}
	}
	return "sign_in", ""
}
