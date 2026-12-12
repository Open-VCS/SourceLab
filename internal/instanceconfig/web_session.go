package instanceconfig

const (
	WebSessionLifetimeKey = "authentication.web_session_lifetime_minutes"
	// DefaultWebSessionLifetimeMinutes preserves the existing 30-day local
	// browser-session deadline when no shorter lifetime is configured.
	DefaultWebSessionLifetimeMinutes int64 = 30 * 24 * 60
	minWebSessionLifetimeMinutes     int64 = 5
)

func webSessionLifetimeSetting() Setting {
	return Setting{
		Key: WebSessionLifetimeKey, Label: "Maximum web session lifetime",
		Description: "Absolute time after sign-in before a browser session expires. Applies to new sessions immediately. Existing sessions keep their recorded expiry; rotating credentials does not extend it. External OIDC sessions may end sooner. Native Lore credentials are unaffected.",
		Constraints: "5–43200 minutes (up to 30 days).",
		Default:     DefaultWebSessionLifetimeMinutes, Env: []string{"VERSIONLAB_WEB_SESSION_LIFETIME_MINUTES"},
		Editable: true, Validate: integerRange(minWebSessionLifetimeMinutes, DefaultWebSessionLifetimeMinutes),
	}
}
