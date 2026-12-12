// Small VersionLab ABI around the pinned rust-uasset package-header parser.
// No filesystem, host imports, or network functionality.
mod blueprint_graph;
mod material_instances;
mod material_graph;
mod metasound_graph;
mod widget_tree;
mod asset_thumbnail;

use std::{collections::BTreeMap, sync::Mutex};

use rust_uasset::{
    object::{Extra, read_object},
    package::{PKG_COOKED, Package, RF_CLASS_DEFAULT_OBJECT},
    property::{Property, Value as PropertyValue},
};
use serde_json::{Value, json};

const INPUT_LIMIT: usize = 4 * 1024 * 1024;
const OUTPUT_LIMIT: usize = 128 * 1024;
const ROW_LIMIT: usize = 64;

static INPUT: Mutex<Vec<u8>> = Mutex::new(Vec::new());
static OUTPUT: Mutex<Vec<u8>> = Mutex::new(Vec::new());
static THUMBNAIL: Mutex<Vec<u8>> = Mutex::new(Vec::new());

#[unsafe(no_mangle)]
pub extern "C" fn prepare(size: u32) -> u32 {
    let size = size as usize;
    if !(4..=INPUT_LIMIT).contains(&size) {
        return 0;
    }
    let mut bytes = INPUT.lock().unwrap();
    *bytes = vec![0; size];
    bytes.as_mut_ptr() as u32
}

fn text(s: &str) -> String {
    s.chars().filter(|c| !c.is_control()).take(180).collect()
}

const DEPENDENCY_LIMIT: usize = 256;

fn long_package_name(value: &str) -> bool {
    if value.len() > 180 || !value.starts_with('/') {
        return false;
    }
    let mut parts = value[1..].split('/');
    matches!((parts.next(), parts.next()), (Some(first), Some(second)) if
        valid_package_segment(first) && valid_package_segment(second) && parts.all(valid_package_segment))
}

fn valid_package_segment(segment: &str) -> bool {
    !segment.is_empty() && segment.chars().all(|c| c.is_alphanumeric() || c == '_' || c == '-')
}

fn dependencies(package: &Package) -> Value {
    let s = &package.summary;
    let mut complete = s.soft_package_references_count >= 0 &&
        s.soft_package_references_count as usize == package.soft_package_references.len() &&
        s.soft_object_paths_count >= 0 && s.soft_object_paths_count as usize == package.soft_object_paths.len();
    let own_name = package.package_path();
    let mut entries = BTreeMap::<&str, (bool, bool)>::new();
    let mut add = |name, soft| {
        if name == own_name.as_str() || name == "None" || name == "" {
            return;
        }
        if !long_package_name(name) || (entries.len() == DEPENDENCY_LIMIT && !entries.contains_key(name)) {
            complete = false;
            return;
        }
        let (import, reference) = entries.entry(name).or_default();
        if soft { *reference = true } else { *import = true }
    };
    for import in &package.imports {
        if import.outer_index == 0 && import.class_name == "Package" {
            add(import.object_name.as_str(), false);
        }
        add(import.package_name.as_str(), false);
    }
    for name in &package.soft_package_references {
        add(name.as_str(), true);
    }
    for path in &package.soft_object_paths {
        // UE serializes a long package name followed by optional ".Asset:Subobject".
        let name = path.split(['.', ':']).next().unwrap_or_default();
        add(name, true);
    }
    json!({
        "complete": complete,
        "entries": entries.into_iter().map(|(path, (imported, soft))|
            json!({ "path":path, "imported":imported, "soft":soft })
        ).collect::<Vec<_>>(),
    })
}

const PROPERTY_LIMIT: usize = 128;

fn bounded_text(value: &str, limit: usize) -> Option<&str> {
    (value.len() <= limit && !value.chars().any(char::is_control)).then_some(value)
}

fn scalar(package: &Package, value: &PropertyValue) -> Option<(&'static str, String)> {
    let (kind, value) = match value {
        PropertyValue::Bool(v) => ("Boolean", v.to_string()),
        PropertyValue::Int(v) => ("Integer", v.to_string()),
        PropertyValue::UInt(v) => ("Unsigned integer", v.to_string()),
        PropertyValue::Float(v) if v.is_finite() => ("Float", v.to_string()),
        PropertyValue::Double(v) if v.is_finite() => ("Double", v.to_string()),
        PropertyValue::Str(v) => ("String", v.clone()),
        PropertyValue::Name(v) => ("Name", v.clone()),
        PropertyValue::Enum(v) => ("Enum", v.clone()),
        PropertyValue::SoftObject(v) => ("Soft object reference", v.clone()),
        PropertyValue::Object(v) if *v == 0 ||
            (*v > 0 && *v as usize <= package.exports.len()) ||
            (*v < 0 && v.unsigned_abs() as usize <= package.imports.len()) =>
            ("Object reference", package.ref_string(*v)),
        // Never claim Struct/array/graph/tail or partially decoded data as a scalar.
        _ => return None,
    };
    Some((kind, value))
}

fn record_properties(
    package: &Package, out: &mut Vec<Value>, properties: &[Property], object: &str, class: &str, row: Option<&str>,
) -> bool {
    for property in properties {
        let Some((kind, value)) = scalar(package, &property.value) else { continue };
        if out.len() >= PROPERTY_LIMIT || bounded_text(&value, 180).is_none() {
            return false;
        }
        let key = property.display_name();
        let Some(name) = bounded_text(&key, 120) else { return false };
        out.push(json!({ "object":object, "class":class, "row":row, "name":name, "kind":kind, "value":value }));
    }
    true
}

fn selected_properties(package: &Package) -> Value {
    let mut entries = Vec::new();
    let complete = (|| {
        if package.uses_unversioned_properties() {
            return false;
        }
        let mut objects = 0;
        for (index, export) in package.exports.iter().enumerate() {
            if !export.is_asset && export.object_flags & RF_CLASS_DEFAULT_OBJECT == 0 {
                continue;
            }
            objects += 1;
            if objects > 16 {
                return false;
            }
            let (Ok(start), Ok(size)) = (usize::try_from(export.serial_offset), usize::try_from(export.serial_size)) else {
                return false;
            };
            if size == 0 {
                continue;
            }
            if size > 128 * 1024 || start.checked_add(size).is_none_or(|end| end > package.data.len()) ||
                export.script_serialization_start_offset < 0 ||
                export.script_serialization_end_offset > export.serial_size {
                return false;
            }
            let parsed = read_object(package, index);
            if !parsed.errors.is_empty() {
                return false;
            }
            let path = package.export_rel_path(parsed.index);
            let (Some(path), Some(class)) = (bounded_text(&path, 120), bounded_text(&parsed.class, 120)) else {
                return false;
            };
            if !record_properties(package, &mut entries, &parsed.properties, path, class, None) {
                return false;
            }
            for extra in &parsed.extras {
                if let Extra::DataTable(rows) = extra {
                    for (row, properties) in rows {
                        let Some(row) = bounded_text(row, 120) else { return false };
                        if !record_properties(package, &mut entries, properties, path, class, Some(row)) {
                            return false;
                        }
                    }
                }
            }
        }
        true
    })();
    json!({ "complete":complete, "entries":entries })
}

fn inspect_with_texture(input: Vec<u8>, include_properties: bool, include_graphs: bool, include_thumbnail: bool) -> Option<Value> {
    let package = Package::from_bytes(input).ok()?;
    let summary = &package.summary;
    let version = &summary.saved_by;
    if summary.unversioned || summary.package_flags & PKG_COOKED != 0 || summary.compression_flags != 0 {
        return None;
    }
    // Legacy UE 5.0.3 packages are admitted only for verified graph families.
    let legacy = (version.major, version.minor, version.patch, summary.file_version_ue5) == (5, 0, 3, 1004);
    let legacy_metasound = if legacy && include_graphs {
        metasound_graph::metasound_graph(&package)
    } else { None };
    let legacy_widget = legacy && include_graphs && package.exports.iter().any(|e| {
        e.outer_index == 0 && e.is_asset && package.obj_name(e.class_index) == "WidgetBlueprint"
    });
    let saved_by = match (version.major, version.minor, summary.file_version_ue5) {
        (5, 0, 1004) if legacy_widget || legacy_metasound.is_some() => Some("5.0.3".into()),
        (5, 1, 1008) | (5, 4, 1012) | (5, 6, 1017) | (5, 7, 1018) | (5, 8, 1018) => {
            Some(format!("{}.{}.{}", version.major, version.minor, version.patch))
        }
        (0, 0, 1018) if version.patch == 0 && version.changelist == 0 && version.branch.is_empty() => None,
        _ => return None,
    };
    let imports: Vec<_> = package.imports.iter().take(ROW_LIMIT)
        .map(|p| json!({ "name":text(&p.object_name), "class":text(&p.class_name), "package":text(&p.package_name) })).collect();
    let exports: Vec<_> = package.exports.iter().take(ROW_LIMIT)
        .map(|p| json!({ "name":text(&p.object_name), "class":text(&package.obj_name(p.class_index)) })).collect();
    let mut value = json!({
        "savedBy":saved_by,
        "packageName":text(&summary.package_name),
        "objectVersion":summary.file_version_ue5,
        "nameCount":package.names.len(),
        "importCount":package.imports.len(),
        "exportCount":package.exports.len(),
        "imports":imports,
        "exports":exports,
        "dependencies":dependencies(&package),
        "properties":if include_properties { selected_properties(&package) } else { json!({ "complete":false, "entries":[] }) },
    });
    if include_graphs {
        let graphs = legacy_metasound
            .or_else(|| metasound_graph::metasound_graph(&package))
            .or_else(|| material_graph::inspect_material_graphs(&package))
            .unwrap_or_else(|| blueprint_graph::inspect_graphs(&package));
        let is_empty = graphs["entries"].as_array().is_some_and(Vec::is_empty);
        if !is_empty || package.exports.iter().any(|export| {
            matches!(package.obj_name(export.class_index).as_str(), "Blueprint" | "WidgetBlueprint" | "AnimBlueprint" | "LevelScriptBlueprint")
        }) {
            value["graphs"] = graphs;
        }
        if let Some(hierarchy) = widget_tree::inspect_widget_tree(&package) {
            value["widgetTree"] = hierarchy;
        }
        if let Some(instance) = material_instances::material_instance(&package) {
            value["materialInstance"] = instance;
        }
    }
    if include_thumbnail {
        let range = if let Some((texture, range)) = asset_thumbnail::inspect_texture(&package) {
            value["texture"] = texture;
            range
        } else if let Some((blueprint, range)) = asset_thumbnail::inspect_blueprint_thumbnail(&package) {
            value["blueprint"] = blueprint;
            Some(range)
        } else {
            None
        };
        if let Some(bytes) = range.and_then(|range| package.data.get(range)) {
            THUMBNAIL.lock().ok()?.extend_from_slice(bytes);
        }
    }
    Some(value)
}

#[cfg(test)]
fn inspect(input: Vec<u8>, include_properties: bool, include_graphs: bool) -> Option<Value> {
    inspect_with_texture(input, include_properties, include_graphs, false)
}

#[unsafe(no_mangle)]
pub extern "C" fn inspect_package(flags: u32) -> u32 {
    let input = std::mem::take(&mut *INPUT.lock().unwrap());
    THUMBNAIL.lock().unwrap().clear();
    let bytes = inspect_with_texture(input, flags & 1 != 0, flags & 2 != 0, flags & 4 != 0).and_then(|mut value| {
        let mut encoded = serde_json::to_vec(&value).ok()?;
        for section in ["widgetTree", "properties", "dependencies", "graphs", "materialInstance"] {
            if encoded.len() <= OUTPUT_LIMIT { break }
            if let Some(part) = value.get_mut(section) {
                *part = json!({ "complete":false, "entries":[] });
                encoded = serde_json::to_vec(&value).ok()?;
            }
        }
        Some(encoded)
    }).unwrap_or_default();
    let mut output = OUTPUT.lock().unwrap();
    if bytes.len() > OUTPUT_LIMIT {
        output.clear();
        return 0;
    }
    *output = bytes;
    output.len() as u32
}

#[unsafe(no_mangle)]
pub extern "C" fn result_pointer() -> u32 {
    OUTPUT.lock().unwrap().as_ptr() as u32
}

#[unsafe(no_mangle)]
pub extern "C" fn thumbnail_size() -> u32 {
    THUMBNAIL.lock().unwrap().len() as u32
}

#[unsafe(no_mangle)]
pub extern "C" fn thumbnail_pointer() -> u32 {
    THUMBNAIL.lock().unwrap().as_ptr() as u32
}
