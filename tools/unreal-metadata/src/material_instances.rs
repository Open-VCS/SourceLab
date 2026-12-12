//! Authored parameter overrides on an uncooked MaterialInstanceConstant.
//! This reads package data only; it does not resolve or evaluate the parent.
use std::collections::BTreeMap;

use rust_uasset::{
    object::read_object,
    package::Package,
    property::{Property, Value as PropertyValue},
};
use serde_json::{Value, json};

const MAX_PARAMETERS: usize = 128;
const MAX_NAME_BYTES: usize = 120;
const MAX_VALUE_BYTES: usize = 360;
const MAX_EXPORT_BYTES: usize = 128 * 1024;

fn bounded(value: &str, limit: usize) -> Option<&str> {
    (!value.is_empty() && value.len() <= limit && !value.chars().any(char::is_control)).then_some(value)
}

fn reference(package: &Package, value: &PropertyValue) -> Option<String> {
    let PropertyValue::Object(index) = value else { return None };
    if (*index > 0 && *index as usize > package.exports.len()) ||
        (*index < 0 && index.unsigned_abs() as usize > package.imports.len()) {
        return None;
    }
    let name = package.ref_string(*index);
    bounded(&name, MAX_VALUE_BYTES)?;
    Some(name)
}

fn field<'a>(fields: &'a [Property], name: &str) -> Option<&'a PropertyValue> {
    fields.iter().find(|p| p.array_index == 0 && p.name == name).map(|p| &p.value)
}

fn parameter_key<'a>(kind: &'static str, entry: &'a PropertyValue) -> Option<(&'static str, &'a str, &'static str, i32)> {
    let info = entry.as_struct()?.get("ParameterInfo")?.as_struct()?;
    let PropertyValue::Name(name) = info.get("Name")? else { return None };
    let name = bounded(name, MAX_NAME_BYTES).filter(|name| *name != "None")?;
    // Engine FMaterialParameterInfo's Index is INDEX_NONE for global parameters.
    // Require the actual serialized fields rather than guessing omitted values.
    let PropertyValue::Enum(association) = info.get("Association")? else { return None };
    let PropertyValue::Int(index) = info.get("Index")? else { return None };
    let index = i32::try_from(*index).ok()?;
    let association = match association.rsplit("::").next()? {
        "GlobalParameter" if index == -1 => "global",
        "LayerParameter" if index >= 0 => "layer",
        "BlendParameter" if index >= 0 => "blend",
        _ => return None,
    };
    Some((kind, name, association, index))
}

fn scalar(value: &PropertyValue) -> Option<String> {
    match value {
        PropertyValue::Float(value) if value.is_finite() => Some(value.to_string()),
        PropertyValue::Double(value) if value.is_finite() => Some(value.to_string()),
        _ => None,
    }
}

fn color(value: &PropertyValue) -> Option<String> {
    let color = value.as_struct().filter(|s| s.type_name == "LinearColor")?;
    Some(format!("({}, {}, {}, {})", scalar(color.get("R")?)?, scalar(color.get("G")?)?, scalar(color.get("B")?)?, scalar(color.get("A")?)?))
}

/// `None` means this package does not contain a Material Instance asset.
/// A false `complete` flag means no definitive override diff should be shown.
pub(crate) fn material_instance(package: &Package) -> Option<Value> {
    let mut objects = package.exports.iter().enumerate().filter(|(_, e)| {
        e.outer_index == 0 && package.obj_name(e.class_index) == "MaterialInstanceConstant" &&
            package.obj_path(e.class_index) == "/Script/Engine.MaterialInstanceConstant"
    });
    let (index, export) = objects.next()?;
    let unavailable = || json!({ "complete":false, "parent":null, "parameters":[] });
    if objects.next().is_some() || package.uses_unversioned_properties() {
        return Some(unavailable());
    }
    let (Ok(start), Ok(size)) = (usize::try_from(export.serial_offset), usize::try_from(export.serial_size)) else {
        return Some(unavailable());
    };
    if size == 0 || size > MAX_EXPORT_BYTES || start.checked_add(size).is_none_or(|end| end > package.data.len()) ||
        export.script_serialization_start_offset < 0 ||
        export.script_serialization_end_offset < export.script_serialization_start_offset ||
        export.script_serialization_end_offset > export.serial_size {
        return Some(unavailable());
    }
    let parsed = read_object(package, index);
    let mut complete = parsed.errors.is_empty() && parsed.undecoded == 0;
    let parent = match field(&parsed.properties, "Parent") {
        None | Some(PropertyValue::Object(0)) => None,
        Some(raw) => {
            let result = reference(package, raw);
            complete &= result.is_some();
            result
        }
    };

    let mut parameters = BTreeMap::new();
    for p in &parsed.properties {
        let (kind, struct_name) = match p.name.as_str() {
            "ScalarParameterValues" => ("scalar", "ScalarParameterValue"),
            "VectorParameterValues" => ("vector", "VectorParameterValue"),
            "TextureParameterValues" => ("texture", "TextureParameterValue"),
            _ => continue,
        };
        let Some(entries) = p.value.as_array().filter(|v| p.array_index == 0 && v.len() <= MAX_PARAMETERS) else {
            complete = false;
            continue;
        };
        for raw in entries {
            let decoded = (|| {
                let key = parameter_key(kind, raw)?;
                let entry = raw.as_struct().filter(|s| s.type_name == struct_name)?;
                let value = entry.get("ParameterValue")?;
                let value = match kind {
                    "scalar" => {
                        if let Some(atlas) = entry.get("AtlasData") {
                            if !matches!(atlas.as_struct()?.get("bIsUsedAsAtlasPosition"), Some(PropertyValue::Bool(false))) {
                                return None;
                            }
                        }
                        scalar(value)?
                    }
                    "vector" => color(value)?,
                    "texture" => reference(package, value)?,
                    _ => return None,
                };
                bounded(&value, MAX_VALUE_BYTES)?;
                Some((key, value))
            })();
            match decoded {
                Some((key, value)) if parameters.len() < MAX_PARAMETERS && !parameters.contains_key(&key) => {
                    parameters.insert(key, value);
                }
                _ => complete = false,
            }
        }
    }
    Some(json!({
        "complete": complete,
        "parent": parent,
        "parameters": parameters.into_iter().map(|((kind, name, association, index), value)|
            json!({ "kind":kind, "name":name, "association":association, "index":index, "value":value })
        ).collect::<Vec<_>>(),
    }))
}

#[cfg(test)]
mod tests {
    use super::*;
    use rust_uasset::property::StructValue;
    use std::path::Path;

    fn structure(name: &str, fields: Vec<Property>) -> PropertyValue {
        PropertyValue::Struct(Box::new(StructValue { type_name: name.into(), fields, native: false }))
    }

    #[test]
    fn identity_requires_exact_serialized_layer_or_global_index() {
        let override_with = |association: &str, index| structure("ScalarParameterValue", vec![Property::new(
            "ParameterInfo", structure("MaterialParameterInfo", vec![
                Property::new("Name", PropertyValue::Name("Roughness".into())),
                Property::new("Association", PropertyValue::Enum(association.into())),
                Property::new("Index", PropertyValue::Int(index)),
            ]),
        )]);
        let layer = override_with("EMaterialParameterAssociation::LayerParameter", 2);
        assert_eq!(parameter_key("scalar", &layer), Some(("scalar", "Roughness", "layer", 2)));
        let blend = override_with("BlendParameter", 2);
        assert_eq!(parameter_key("scalar", &blend), Some(("scalar", "Roughness", "blend", 2)));
        assert!(parameter_key("scalar", &override_with("GlobalParameter", 0)).is_none());
        assert!(parameter_key("scalar", &override_with("LayerParameter", -1)).is_none());
        assert!(scalar(&PropertyValue::Float(f32::NAN)).is_none());
    }

    #[test]
    fn ue58_authored_material_instance_references_and_overrides() {
        let Ok(root) = std::env::var("VERSIONLAB_TEST_UNREAL_FIXTURES") else {
            eprintln!("Skipping optional real Material Instance fixtures");
            return;
        };
        let read = |name| {
            let path = Path::new(&root).join(name);
            let package = Package::from_bytes(std::fs::read(path).unwrap()).unwrap();
            let version = &package.summary.saved_by;
            assert_eq!((version.major, version.minor, version.patch), (5, 8, 2));
            material_instance(&package).unwrap()
        };
        let before = read("MI_GRT_MWAM_DesertExample.uasset");
        let after = read("MI_GRT_MWAM_IslandExample.uasset");
        assert_eq!(before["complete"], true);
        assert_eq!(after["complete"], true);
        assert_eq!(before["parent"], "/GRT/Materials/VHFM/M_GRT_MWAM_Master.M_GRT_MWAM_Master");
        assert_eq!(before["parent"], after["parent"]);
        let find = |asset: &Value, kind, name| {
            asset["parameters"].as_array().unwrap().iter()
                .find(|p| p["kind"] == kind && p["name"] == name).cloned()
        };
        assert_eq!(find(&before, "scalar", "SlopePower").unwrap(),
            json!({ "kind":"scalar", "name":"SlopePower", "association":"global", "index":-1, "value":"2.5" }));
        assert_eq!(find(&after, "scalar", "SlopePower").unwrap()["value"], "4");
        assert_eq!(find(&before, "texture", "GrassBaseColor").unwrap()["value"],
            "/Game/MWLandscapeAutoMaterial/Textures/Ground/TEX_MWAM_SandA_col.TEX_MWAM_SandA_col");
        assert!(find(&after, "texture", "GrassBaseColor").is_none());
        assert!(find(&before, "scalar", "GrassRoughness").is_none());
        assert_eq!(find(&after, "scalar", "GrassRoughness").unwrap()["value"], "0.8");
    }
}
