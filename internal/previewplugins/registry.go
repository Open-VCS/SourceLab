// Package previewplugins identifies VersionLab's bundled, opt-in preview features.
// Its registry describes only built-ins; it does not load external code.
package previewplugins

import "strings"

type ID string

const (
	Raster ID = "raster"
	Media  ID = "media"
	GLB    ID = "glb"
	Unreal ID = "unreal"
)

// Surface is an actual built-in preview entry point, not a loadable hook API.
type Surface string

const (
	RasterFile       Surface = "raster_file"
	RasterComparison Surface = "raster_comparison"
	MediaPlayback    Surface = "media_playback"
	GLBGeometry      Surface = "glb_geometry"
	UnrealMetadata   Surface = "unreal_metadata"
)

type Descriptor struct {
	ID          ID
	Name        string
	Description string
	Surfaces    [2]Surface
}

func (d Descriptor) SettingKey() string { return "preview_plugins." + string(d.ID) }
func (d Descriptor) EnvironmentVariable() string {
	return "VERSIONLAB_PREVIEW_" + strings.ToUpper(string(d.ID))
}

var builtins = [...]Descriptor{
	{Raster, "Raster image preview", "Preview supported raster images, PNG and JPEG revision comparisons, and pinned repository Markdown images (including passive SVG).", [2]Surface{RasterFile, RasterComparison}},
	{Unreal, "Unreal Engine Asset Inspector", "Inspect supported Unreal editor packages, recorded dependencies, graphs, widget hierarchies, and material overrides in a bounded browser worker.", [2]Surface{UnrealMetadata}},
	{Media, "Audio and video preview", "Play pinned WAV audio and WebM video files in the repository viewer.", [2]Surface{MediaPlayback}},
	{GLB, "3D geometry preview", "Inspect pinned static, untextured GLB, self-contained glTF and OBJ geometry in the isolated repository viewer.", [2]Surface{GLBGeometry}},
}

// All returns the built-ins in their display order. Callers receive a copy.
func All() []Descriptor {
	return append([]Descriptor(nil), builtins[:]...)
}

func Lookup(id ID) (Descriptor, bool) {
	for _, descriptor := range builtins {
		if descriptor.ID == id {
			return descriptor, true
		}
	}
	return Descriptor{}, false
}

// ForSurface resolves a real preview entry point to its owning switch.
func ForSurface(surface Surface) ID {
	if surface == "" {
		return ""
	}
	for _, descriptor := range builtins {
		for _, supported := range descriptor.Surfaces {
			if supported == surface {
				return descriptor.ID
			}
		}
	}
	return ""
}
