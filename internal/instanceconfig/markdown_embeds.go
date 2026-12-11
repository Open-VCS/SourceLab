package instanceconfig

const (
	MarkdownEmbedsEnabledKey  = "markdown_embeds.enabled"
	MarkdownYouTubeEnabledKey = "markdown_embeds.youtube_enabled"
	MarkdownFigmaEnabledKey   = "markdown_embeds.figma_enabled"
)

// MarkdownEmbedProviders is the effective provider policy. Read it from one
// published configuration snapshot so concurrent setting updates cannot mix
// the old master switch with a newly enabled provider.
type MarkdownEmbedProviders struct {
	YouTube bool `json:"youtube"`
	Figma   bool `json:"figma"`
}

func (m *Manager) MarkdownEmbedProviders() MarkdownEmbedProviders {
	if m == nil {
		return MarkdownEmbedProviders{}
	}
	snapshot := m.live.Load()
	if snapshot == nil || (*snapshot)[MarkdownEmbedsEnabledKey] != true {
		return MarkdownEmbedProviders{}
	}
	return MarkdownEmbedProviders{
		YouTube: (*snapshot)[MarkdownYouTubeEnabledKey] == true,
		Figma:   (*snapshot)[MarkdownFigmaEnabledKey] == true,
	}
}
