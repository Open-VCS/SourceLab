package previewplugins

import "testing"

func TestBuiltinsAreKnownAndStable(t *testing.T) {
	descriptors := All()
	if len(descriptors) != 4 {
		t.Fatalf("builtin count = %d", len(descriptors))
	}
	for i, expected := range []struct {
		id       ID
		key, env string
	}{
		{Raster, "preview_plugins.raster", "VERSIONLAB_PREVIEW_RASTER"},
		{Unreal, "preview_plugins.unreal", "VERSIONLAB_PREVIEW_UNREAL"},
		{Media, "preview_plugins.media", "VERSIONLAB_PREVIEW_MEDIA"},
		{GLB, "preview_plugins.glb", "VERSIONLAB_PREVIEW_GLB"},
	} {
		d, ok := Lookup(expected.id)
		if !ok || d != descriptors[i] || d.SettingKey() != expected.key || d.EnvironmentVariable() != expected.env || d.Name == "" || d.Description == "" {
			t.Fatalf("bad descriptor for %s: %+v", expected.id, d)
		}
	}
	descriptors[0] = Descriptor{}
	if d, _ := Lookup(Raster); d.ID != Raster {
		t.Fatal("All exposed mutable registry state")
	}
	if _, ok := Lookup(ID("unknown")); ok {
		t.Fatal("unknown ID was admitted")
	}
}

func TestLookupPreviewEntryPoints(t *testing.T) {
	for surface, id := range map[Surface]ID{
		RasterFile: Raster, RasterComparison: Raster, MediaPlayback: Media, GLBGeometry: GLB, UnrealMetadata: Unreal,
		"": "", "unknown": "",
	} {
		if got := ForSurface(surface); got != id {
			t.Fatalf("surface %q uses %q, want %q", surface, got, id)
		}
	}
}
