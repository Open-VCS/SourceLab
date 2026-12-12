//! Read Unreal's saved editor thumbnail, not bulk data or a sibling image.
use rust_uasset::package::Package;
use serde_json::{Value, json};
use std::ops::Range;

pub const MAX_THUMBNAIL_BYTES: usize = 256 * 1024;
const MAX_THUMBNAIL_EDGE: u32 = 512;

fn thumbnail(
    package: &Package,
    asset: &str,
    class_matches: impl Fn(&str) -> bool,
) -> Option<(Range<usize>, Value)> {
    let table = usize::try_from(package.summary.thumbnail_table_offset).ok()?;
    let registry = usize::try_from(package.summary.asset_registry_data_offset).ok()?;
    if table < 128 || registry <= table || registry > package.data.len() {
        return None;
    }
    // Restrict FString allocations to the bounded thumbnail table itself.
    let mut reader = rust_uasset::reader::Reader::new(package.data.get(table..registry)?);
    if reader.len() > 32 * 1024 {
        return None;
    }
    let count = reader.count(12).ok()?;
    if count > 64 {
        return None;
    }
    let mut offset = None;
    for _ in 0..count {
        let class = reader.fstring().ok()?;
        let name = reader.fstring().ok()?;
        let entry = reader.i32().ok()?;
        if class_matches(&class) && name == asset {
            if offset.is_some() {
                return None;
            }
            offset = Some(usize::try_from(entry).ok()?);
        }
    }
    let offset = offset?;
    if offset < 128 || offset >= table {
        return None;
    }
    let mut payload = rust_uasset::reader::Reader::new(package.data.get(offset..table)?);
    let width = u32::try_from(payload.i32().ok()?).ok()?;
    let signed_height = payload.i32().ok()?;
    let height = signed_height.unsigned_abs();
    let length = usize::try_from(payload.i32().ok()?).ok()?;
    if width == 0
        || height == 0
        || width > MAX_THUMBNAIL_EDGE
        || height > MAX_THUMBNAIL_EDGE
        || length == 0
        || length > MAX_THUMBNAIL_BYTES
    {
        return None;
    }
    let image = payload.bytes(length).ok()?;
    let mime = if signed_height > 0 && image.starts_with(b"\x89PNG\r\n\x1a\n") {
        "image/png"
    } else if signed_height < 0 && image.starts_with(b"\xff\xd8\xff") {
        "image/jpeg"
    } else {
        return None;
    };
    let start = offset.checked_add(12)?;
    Some((
        start..start.checked_add(length)?,
        json!({ "width":width, "height":height, "mime":mime }),
    ))
}

fn texture_class(class: &str) -> bool {
    matches!(class, "Texture2D" | "/Script/Engine.Texture2D")
}

fn safe_enum(value: &str) -> Option<&str> {
    (!value.is_empty()
        && value.len() <= 48
        && value
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || matches!(b, b' ' | b'_' | b'-')))
    .then_some(value)
}

fn source_size(value: &str) -> Option<(u32, u32)> {
    let (width, height) = value.split_once('x')?;
    let width = width.parse::<u32>().ok()?;
    let height = height.parse::<u32>().ok()?;
    (width > 0 && height > 0).then_some((width, height))
}

pub fn inspect_texture(package: &Package) -> Option<(Value, Option<Range<usize>>)> {
    let mut textures = package.exports.iter().filter(|export| {
        export.is_asset
            && export.outer_index == 0
            && texture_class(&package.obj_name(export.class_index))
    });
    let export = textures.next()?;
    if textures.next().is_some() {
        return None;
    }
    let name = super::bounded_text(&export.object_name, 120)?;
    let mut value = json!({ "name":name });
    let mut registry = package
        .asset_registry
        .iter()
        .filter(|entry| entry.object_path == name && texture_class(&entry.object_class));
    if let Some(entry) = registry.next().filter(|_| registry.next().is_none()) {
        let tag = |key: &str| {
            let mut values = entry.tags.iter().filter(|(name, _)| name == key);
            let (_, value) = values.next()?;
            values.next().is_none().then_some(value.as_str())
        };
        if let Some((width, height)) = tag("Dimensions").and_then(source_size) {
            value["sourceSize"] = json!({ "width":width, "height":height });
        }
        for (tag_name, field) in [
            ("SourceFormat", "sourceFormat"),
            ("Format", "pixelFormat"),
            ("CompressionSettings", "compressionSettings"),
            ("SourceCompression", "sourceCompression"),
        ] {
            if let Some(display) = tag(tag_name)
                .filter(|v| *v != "unknown")
                .and_then(safe_enum)
            {
                value[field] = json!(display);
            }
        }
        if let Some(srgb) = tag("SRGB") {
            match srgb {
                "True" => value["srgb"] = json!(true),
                "False" => value["srgb"] = json!(false),
                _ => {}
            }
        }
    }
    let range = thumbnail(package, name, texture_class).map(|(range, metadata)| {
        value["thumbnail"] = metadata;
        range
    });
    Some((value, range))
}

fn blueprint_class(class: &str) -> bool {
    matches!(class, "Blueprint" | "/Script/Engine.Blueprint")
}

pub fn inspect_blueprint_thumbnail(package: &Package) -> Option<(Value, Range<usize>)> {
    let mut blueprints = package.exports.iter().filter(|export| {
        export.is_asset
            && export.outer_index == 0
            && blueprint_class(&package.obj_name(export.class_index))
    });
    let export = blueprints.next()?;
    if blueprints.next().is_some() {
        return None;
    }
    let name = super::bounded_text(&export.object_name, 120)?;
    let (range, thumbnail) = thumbnail(package, name, blueprint_class)?;
    Some((json!({ "name":name, "thumbnail":thumbnail }), range))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::{fs, path::PathBuf};

    #[test]
    fn uses_actual_editor_thumbnails_and_allowlisted_registry_tags() {
        let Some(root) = std::env::var_os("VERSIONLAB_TEST_UNREAL_FIXTURES") else {
            return;
        };
        let root = PathBuf::from(root);
        for (name, texture_name, edge) in [
            ("TextureFlame_UE56.uasset", "T_FlameMask", 1024),
            ("TextureBrush_UE57.uasset", "T_Brush_Hard", 512),
            ("TextureBrush_UE58.uasset", "T_Brush_Hard", 512),
        ] {
            let bytes = fs::read(root.join(name)).unwrap();
            let mut package = Package::from_bytes(bytes).unwrap();
            let (texture, range) = inspect_texture(&package).unwrap();
            assert_eq!(texture["name"], texture_name, "{name}");
            assert_eq!(texture["sourceSize"], json!({"width":edge,"height":edge}));
            assert_eq!(
                texture["thumbnail"],
                json!({"width":256,"height":256,"mime":"image/jpeg"})
            );
            assert_eq!(texture["srgb"], edge == 1024);
            if edge == 1024 {
                assert_eq!(texture["pixelFormat"], "DXT1");
            }
            assert!(texture.get("AssetImportData").is_none());
            let range = range.unwrap();
            assert!(package.data[range.clone()].starts_with(b"\xff\xd8\xff"));
            // Oversized encoded dimensions must not produce any image; existing metadata survives.
            package.data[range.start - 12..range.start - 8].copy_from_slice(&513_i32.to_le_bytes());
            let (texture, range) = inspect_texture(&package).unwrap();
            assert!(texture.get("thumbnail").is_none());
            assert!(range.is_none());
            // Packages with missing/corrupt thumbnail tables also retain independently validated tags.
            package.summary.thumbnail_table_offset = -1;
            let (texture, range) = inspect_texture(&package).unwrap();
            assert_eq!(texture["sourceSize"], json!({"width":edge,"height":edge}));
            assert!(range.is_none());
        }
    }

    #[test]
    fn reads_saved_blueprint_image_instead_of_the_generated_class_record() {
        let Some(root) = std::env::var_os("VERSIONLAB_TEST_UNREAL_FIXTURES") else {
            return;
        };
        let root = PathBuf::from(root);
        let package =
            Package::from_bytes(fs::read(root.join("BlueprintFireball_UE56.uasset")).unwrap())
                .unwrap();
        let (preview, range) = inspect_blueprint_thumbnail(&package).unwrap();
        assert_eq!(preview["name"], "BP_Fireball");
        assert_eq!(
            preview["thumbnail"],
            json!({"width":256,"height":256,"mime":"image/jpeg"})
        );
        assert_eq!(range.len(), 4673);
        assert!(package.data[range].starts_with(b"\xff\xd8\xff"));
        assert!(thumbnail(&package, "BP_Fireball", texture_class).is_none());
        assert!(thumbnail(&package, "BP_Fireball_C", blueprint_class).is_none());
        let no_image =
            Package::from_bytes(fs::read(root.join("BP_BrushBaker.uasset")).unwrap()).unwrap();
        assert!(inspect_blueprint_thumbnail(&no_image).is_none());
    }
}
