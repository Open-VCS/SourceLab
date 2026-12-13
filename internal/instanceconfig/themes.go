package instanceconfig

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
)

const MotionKey = "instance.motion"
const MotionOverrideKey = "instance.motion_override"
const ThemeCatalogKey = "instance.themes"
const defaultCatalog = `{"default":"sourcelab","enforced":false,"enabled":["sourcelab","graphite","midnight","nord","dracula","forest"],"custom":[]}`

type ThemeCatalog struct {
	Default  string   `json:"default"`
	Enforced bool     `json:"enforced"`
	Enabled  []string `json:"enabled"`
	Custom   []Theme  `json:"custom"`
}

type Theme struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Light   map[string]string `json:"light"`
	Dark    map[string]string `json:"dark"`
	Font    string            `json:"font"`
	Spacing int               `json:"spacing"`
	Border  int               `json:"border"`
	Radius  int               `json:"radius"`
	Shadow  int               `json:"shadow"`
	Opacity int               `json:"opacity"`
}

var themeID = regexp.MustCompile("^custom-[a-z0-9-]{1,48}$")
var themeName = regexp.MustCompile(`^[\p{L}\p{N} ._()-]{1,48}$`)
var themeColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func validColors(colors map[string]string) bool {
	keys := []string{"canvas", "surface", "ink", "muted", "line", "accent", "brand", "error", "success"}
	if len(colors) != len(keys) {
		return false
	}
	for _, key := range keys {
		if !themeColor.MatchString(colors[key]) {
			return false
		}
	}
	return true
}

func validateThemes(value any) error {
	raw := value.(string)
	invalid := errors.New("use a valid theme catalog with an enabled default and at most 32 custom themes")
	if len(raw) > 48<<10 {
		return invalid
	}
	var c ThemeCatalog
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&c) != nil || decoder.Decode(new(any)) != io.EOF || c.Custom == nil || len(c.Custom) > 32 || !slices.Contains(c.Enabled, c.Default) {
		return invalid
	}
	ids := []string{"sourcelab", "graphite", "midnight", "nord", "dracula", "forest"}
	for _, t := range c.Custom {
		if !themeID.MatchString(t.ID) || slices.Contains(ids, t.ID) || !themeName.MatchString(t.Name) || strings.TrimSpace(t.Name) == "" ||
			!validColors(t.Light) || !validColors(t.Dark) || !slices.Contains([]string{"jakarta", "system", "serif", "mono"}, t.Font) ||
			t.Spacing < 80 || t.Spacing > 120 || t.Border < 1 || t.Border > 3 || t.Radius < 0 || t.Radius > 24 ||
			t.Shadow < 0 || t.Shadow > 50 || t.Opacity < 60 || t.Opacity > 100 {
			return invalid
		}
		ids = append(ids, t.ID)
	}
	for i, id := range c.Enabled {
		if !slices.Contains(ids, id) || slices.Contains(c.Enabled[:i], id) {
			return invalid
		}
	}
	return nil
}

// PublicThemes omits disabled designs and any alternatives under enforcement.
func (m *Manager) PublicThemes() *ThemeCatalog {
	if m == nil {
		return nil
	}
	raw, _ := m.Value(ThemeCatalogKey).(string)
	if raw == defaultCatalog || raw == "" {
		return nil
	}
	var c ThemeCatalog
	if json.Unmarshal([]byte(raw), &c) != nil {
		return nil
	}
	if c.Enforced {
		c.Enabled = []string{c.Default}
	}
	c.Custom = slices.DeleteFunc(c.Custom, func(t Theme) bool { return !slices.Contains(c.Enabled, t.ID) })
	return &c
}

type Motion struct {
	Level    string `json:"level"`
	Override bool   `json:"override"`
}

func (m *Manager) PublicMotion() *Motion {
	if m == nil {
		return nil
	}
	snapshot := m.live.Load()
	if snapshot == nil {
		return nil
	}
	level, _ := (*snapshot)[MotionKey].(string)
	override, _ := (*snapshot)[MotionOverrideKey].(bool)
	if level == "full" && override {
		return nil
	}
	return &Motion{level, override && level != "disabled"}
}

const SchemeKey = "instance.color_scheme"

func (m *Manager) PublicScheme() string {
	if m != nil {
		if scheme, _ := m.Value(SchemeKey).(string); scheme == "light" || scheme == "dark" {
			return scheme
		}
	}
	return ""
}

func (m *Manager) PermitsAppearance(theme, scheme, motion string) bool {
	if scheme != "" && !slices.Contains([]string{"system", "light", "dark"}, scheme) {
		return false
	}
	if motion != "" {
		policy := m.PublicMotion()
		if !slices.Contains([]string{"full", "reduced", "disabled"}, motion) || (policy != nil && !policy.Override) {
			return false
		}
	}
	if theme == "" && scheme == "" {
		return true
	}
	catalog := m.PublicThemes()
	if catalog == nil {
		catalog = &ThemeCatalog{}
		if json.Unmarshal([]byte(defaultCatalog), catalog) != nil {
			return false
		}
	}
	return !catalog.Enforced && (theme == "" || slices.Contains(catalog.Enabled, theme))
}
