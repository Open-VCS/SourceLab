package repoapi

import (
	"os"
	"strings"
	"testing"
)

func TestPassiveMarkdownSVG(t *testing.T) {
	diagram, err := os.Open("../../Docs/assets/versionlab-architecture.svg")
	if err != nil {
		t.Fatal(err)
	}
	defer diagram.Close()
	if !passiveMarkdownSVG(diagram) {
		t.Fatal("the VersionLab README architecture diagram must render")
	}

	const opening = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16">`
	for name, input := range map[string]string{
		"script":                 opening + `<script>unsafe</script></svg>`,
		"foreign namespace":      opening + `<g xmlns="urn:other"/></svg>`,
		"remote image":           opening + `<image href="https://example.invalid/a.png"/></svg>`,
		"external paint":         opening + `<rect fill="url(https://example.invalid/a)"/></svg>`,
		"event attribute":        opening + `<rect onload="unsafe"/></svg>`,
		"css":                    opening + `<style>rect { display: none }</style></svg>`,
		"processing instruction": `<?xml-stylesheet href="s.css"?>` + opening + `</svg>`,
		"directive":              `<!DOCTYPE svg>` + opening + `</svg>`,
		"multiple roots":         opening + `</svg>` + opening + `</svg>`,
		"infinite viewport":      strings.Replace(opening, "16 16", "1e999 16", 1) + "</svg>",
		"too large":              opening + "<title>" + strings.Repeat("a", maxMarkdownSVGBytes) + "</title></svg>",
		"wrong format":           "<html></html>",
	} {
		t.Run(name, func(t *testing.T) {
			if passiveMarkdownSVG(strings.NewReader(input)) {
				t.Fatal("unsupported SVG passed validation")
			}
		})
	}
}
