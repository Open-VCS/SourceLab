package authapi

import "testing"

func TestLoreRemoteURLUsesAdvertisedLoreEndpoint(t *testing.T) {
	tests := []struct {
		name          string
		lorePublicURL string
		publicURL     string
		lorePort      int
		want          string
	}{
		{
			name:          "native lore endpoint keeps explicit port",
			lorePublicURL: "lore://lore.example.com:41337",
			publicURL:     "https://code.example.com",
			lorePort:      41337,
			want:          "lore://lore.example.com:41337",
		},
		{
			name:          "secure lore endpoint keeps its scheme",
			lorePublicURL: "lores://lore.example.com",
			publicURL:     "https://code.example.com",
			lorePort:      44444,
			want:          "lores://lore.example.com:44444",
		},
		{
			name:          "https proxy URL maps to lores",
			lorePublicURL: "https://lore.example.com:8443",
			publicURL:     "https://code.example.com",
			lorePort:      41337,
			want:          "lores://lore.example.com:8443",
		},
		{
			name:          "loopback lore endpoint is replaced for a public deployment",
			lorePublicURL: "lore://127.0.0.1:41337",
			publicURL:     "https://code.example.com",
			lorePort:      41337,
			want:          "lores://code.example.com:41337",
		},
		{
			name:      "missing lore endpoint falls back to the web origin",
			publicURL: "https://code.example.com",
			lorePort:  41337,
			want:      "lores://code.example.com:41337",
		},
		{
			name:          "loopback deployment keeps the managed lore port",
			lorePublicURL: "lore://127.0.0.1:41337",
			publicURL:     "http://localhost:8080",
			lorePort:      41337,
			want:          "lore://127.0.0.1:41337",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := loreRemoteURL(test.lorePublicURL, test.publicURL, test.lorePort); got != test.want {
				t.Fatalf("loreRemoteURL(%q, %q, %d) = %q, want %q",
					test.lorePublicURL, test.publicURL, test.lorePort, got, test.want)
			}
		})
	}
}

func TestAdvertisedAuthURL(t *testing.T) {
	tests := []struct {
		name      string
		authURL   string
		publicURL string
		want      string
	}{
		{
			name:      "explicit auth URL is trimmed",
			authURL:   "https://auth.example.com/",
			publicURL: "https://code.example.com",
			want:      "https://auth.example.com",
		},
		{
			name:      "empty auth URL falls back to the public URL",
			publicURL: "https://code.example.com",
			want:      "https://code.example.com",
		},
		{
			name:      "loopback auth URL is replaced for a public deployment",
			authURL:   "http://127.0.0.1:8080",
			publicURL: "https://code.example.com",
			want:      "https://code.example.com",
		},
		{
			name:      "loopback deployment keeps a loopback auth URL",
			authURL:   "http://127.0.0.1:8080",
			publicURL: "http://localhost:8080",
			want:      "http://127.0.0.1:8080",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := advertisedAuthURL(test.authURL, test.publicURL); got != test.want {
				t.Fatalf("advertisedAuthURL(%q, %q) = %q, want %q",
					test.authURL, test.publicURL, got, test.want)
			}
		})
	}
}

func TestLoadConfigReadsLoreEndpoints(t *testing.T) {
	t.Setenv("VERSIONLAB_PUBLIC_URL", "https://code.example.com")
	t.Setenv("VERSIONLAB_LORE_PUBLIC_URL", "lore://lore.example.com:44444")
	t.Setenv("VERSIONLAB_LORE_AUTH_URL", "https://auth.example.com/")
	t.Setenv("VERSIONLAB_LORE_PORT", "44444")

	cfg := loadConfig()
	if cfg.lorePublicURL != "lore://lore.example.com:44444" {
		t.Fatalf("lorePublicURL = %q", cfg.lorePublicURL)
	}
	if cfg.loreAuthURL != "https://auth.example.com" {
		t.Fatalf("loreAuthURL = %q", cfg.loreAuthURL)
	}
}
