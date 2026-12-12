use std::collections::{BTreeMap, BTreeSet};

use rust_uasset::{
    object::{Object, read_object},
    package::Package,
    property::{StructValue, Value as AssetValue},
};
use serde_json::{Value, json};

// One package-local base material, not material instances, function bodies,
// subgraph boundaries, cooked shader maps, or compiled shader behavior.
const MAX_NODES: usize = 128;
const MAX_PINS: usize = 64;
const MAX_WIRES: usize = 512;
const MAX_EXPORT_BYTES: usize = 128 * 1024;

fn extract(package: &Package, index: i32) -> Option<Object> {
    let index = usize::try_from(index.checked_sub(1)?).ok()?;
    let row = package.exports.get(index)?;
    let start = usize::try_from(row.serial_offset).ok()?;
    let size = usize::try_from(row.serial_size).ok()?;
    if size == 0
        || size > MAX_EXPORT_BYTES
        || start.checked_add(size)? > package.data.len()
        || row.script_serialization_start_offset < 0
        || row.script_serialization_end_offset > row.serial_size
    {
        return None;
    }
    let object = read_object(package, index);
    (object.errors.is_empty() && object.undecoded == 0).then_some(object)
}

fn text(s: &str) -> String {
    s.chars().filter(|c| !c.is_control()).take(150).collect()
}

fn coordinate(object: &Object, key: &str) -> Option<i32> {
    match object.prop(key) {
        Some(AssetValue::Int(i)) => i32::try_from(*i).ok(),
        _ => None,
    }
}

fn input_struct(name: &str) -> bool {
    matches!(
        name,
        "ExpressionInput"
            | "MaterialAttributesInput"
            | "ColorMaterialInput"
            | "ScalarMaterialInput"
            | "ShadingModelMaterialInput"
            | "SubstrateMaterialInput"
            | "VectorMaterialInput"
            | "Vector2MaterialInput"
    )
}

fn constant(value: &AssetValue, depth: usize) -> Option<String> {
    match value {
        AssetValue::Int(x) => Some(x.to_string()),
        AssetValue::UInt(x) => Some(x.to_string()),
        AssetValue::Float(x) if x.is_finite() => Some(x.to_string()),
        AssetValue::Double(x) if x.is_finite() => Some(x.to_string()),
        AssetValue::Bool(x) => Some(x.to_string()),
        AssetValue::Struct(x)
            if depth == 0
                && matches!(
                    x.type_name.as_str(),
                    "Color" | "LinearColor" | "Vector3f" | "Vector2f"
                )
                && x.fields.len() <= 4 =>
        {
            let items: Option<Vec<_>> = x
                .fields
                .iter()
                .map(|p| constant(&p.value, depth + 1).map(|v| format!("{}={v}", p.name)))
                .collect();
            Some(items?.join(", "))
        }
        _ => None,
    }
}

fn mask(input: &StructValue) -> String {
    if !matches!(input.get("Mask"), Some(AssetValue::Int(1))) {
        return String::new();
    }
    ['R', 'G', 'B', 'A']
        .into_iter()
        .filter(|channel| {
            matches!(
                input.get(&format!("Mask{channel}")),
                Some(AssetValue::Int(1))
            )
        })
        .collect()
}

struct Input {
    id: String,
    name: String,
    kind: String,
    default_value: Option<String>,
    source: Option<(i32, i64)>,
}

fn decode_input(id: String, row: &StructValue) -> Option<Input> {
    let AssetValue::Object(source) = row.get("Expression")? else {
        return None;
    };
    let AssetValue::Int(slot) = row.get("OutputIndex")? else {
        return None;
    };
    let channels = mask(row);
    let kind = if channels.is_empty() {
        row.type_name.clone()
    } else {
        format!("{} · {channels}", row.type_name)
    };
    let name = match row.get("InputName") {
        Some(AssetValue::Name(name)) if !name.is_empty() && name != "None" => text(name),
        _ => id.clone(),
    };
    let default_value = if matches!(row.get("UseConstant"), Some(AssetValue::Bool(true))) {
        Some(constant(row.get("Constant")?, 0)?)
    } else {
        None
    };
    if !(-1..64).contains(slot) || (*source != 0 && *slot < 0) {
        return None;
    }
    Some(Input {
        id,
        name,
        kind,
        default_value,
        source: (*source != 0).then_some((*source, *slot)),
    })
}

fn walk(value: &AssetValue, path: String, depth: usize, out: &mut Vec<Input>, complete: &mut bool) {
    // Walk only the bounded tagged representation; never search opaque bytes
    // for patterns resembling links. Inputs nested in property structs such as
    // material function call records retain the exact property path.
    if depth > 4 || out.len() >= MAX_PINS || path.len() > 340 {
        *complete = false;
        return;
    }
    match value {
        AssetValue::Struct(s) if input_struct(&s.type_name) => {
            if let Some(input) = decode_input(path, s) {
                out.push(input);
            } else {
                *complete = false;
            }
        }
        AssetValue::Struct(s) if !s.native => {
            if s.fields.len() > 64 {
                *complete = false;
            }
            for p in s.fields.iter().take(64) {
                walk(
                    &p.value,
                    format!("{path}.{}", p.display_name()),
                    depth + 1,
                    out,
                    complete,
                );
            }
        }
        AssetValue::Array(rows) => {
            if rows.len() > 64 {
                *complete = false;
            }
            for (i, v) in rows.iter().take(64).enumerate() {
                walk(v, format!("{path}[{i}]"), depth + 1, out, complete);
            }
        }
        AssetValue::Raw { type_name, .. } if input_struct(type_name) => *complete = false,
        _ => {}
    }
}

fn inputs(object: &Object, complete: &mut bool) -> Vec<Input> {
    let mut found = Vec::new();
    for p in &object.properties {
        if p.name != "ExpressionCollection" {
            walk(&p.value, p.display_name(), 0, &mut found, complete);
        }
    }
    let mut used = BTreeSet::new();
    found.retain(|p| {
        let ok = !p.id.chars().any(char::is_control) && used.insert(p.id.clone());
        if !ok {
            *complete = false;
        }
        ok
    });
    found
}

struct Node {
    id: String,
    title: String,
    kind: String,
    x: Option<i32>,
    y: Option<i32>,
    inputs: Vec<Input>,
}

fn title(object: &Object) -> String {
    let caption = object
        .class
        .strip_prefix("MaterialExpression")
        .unwrap_or(&object.class);
    let parameter = match object.prop("ParameterName") {
        Some(AssetValue::Name(name)) if name != "None" => format!(" · {name}"),
        _ => String::new(),
    };
    let value = object
        .prop("DefaultValue")
        .and_then(|v| constant(v, 0))
        .map(|v| format!(" = {v}"))
        .unwrap_or_default();
    text(&format!("{caption}{parameter}{value}"))
}

pub(crate) fn inspect_material_graphs(package: &Package) -> Option<Value> {
    let mut roots = package
        .exports
        .iter()
        .enumerate()
        .filter(|(_, e)| e.outer_index == 0 && package.obj_name(e.class_index) == "Material");
    let (index, root_export) = roots.next()?;
    let no_graph = || json!({ "complete": false, "entries": [] });
    if roots.next().is_some() || package.uses_unversioned_properties() {
        return Some(no_graph());
    }
    let root_index = i32::try_from(index).ok()?.checked_add(1)?;
    let Some(root) = extract(package, root_index) else {
        return Some(no_graph());
    };
    let editor_index = match root.prop("EditorOnlyData") {
        Some(AssetValue::Object(i)) if *i > 0 => *i,
        _ => return Some(no_graph()),
    };
    let Some(editor) = extract(package, editor_index) else {
        return Some(no_graph());
    };
    if editor.class != "MaterialEditorOnlyData" || package.outer_of(editor_index) != root_index {
        return Some(no_graph());
    }
    let rows = match editor.prop("ExpressionCollection") {
        Some(AssetValue::Struct(s)) if s.type_name == "MaterialExpressionCollection" => {
            match s.get("Expressions") {
                Some(AssetValue::Array(a)) => a.as_slice(),
                None => &[],
                _ => return Some(no_graph()),
            }
        }
        _ => return Some(no_graph()),
    };
    let mut complete = rows.len() < MAX_NODES;
    let mut nodes = BTreeMap::new();
    let mut ids = BTreeSet::new();
    for row in rows.iter().take(MAX_NODES - 1) {
        let AssetValue::Object(i) = row else {
            complete = false;
            continue;
        };
        if *i == 0 {
            continue;
        }
        let Some(object) = extract(package, *i) else {
            complete = false;
            continue;
        };
        if !object.class.starts_with("MaterialExpression")
            || package.outer_of(*i) != root_index
            || nodes.contains_key(i)
        {
            complete = false;
            continue;
        }
        let id = match object.prop("MaterialExpressionGuid") {
            Some(AssetValue::Guid(guid)) if guid.0 != [0; 16] => {
                format!("material-expression:{guid}")
            }
            _ => {
                complete = false;
                let name = package.obj_name(*i);
                if name.is_empty() || name.len() > 310 || name.chars().any(char::is_control) {
                    continue;
                }
                format!("material-export:{name}")
            }
        };
        if !ids.insert(id.clone()) {
            complete = false;
            continue;
        }
        if object.class.contains("Composite")
            || object.class.contains("PinBase")
            || object.class.contains("NamedReroute")
            || object.class.contains("MaterialFunctionCall")
        {
            // Their extra editor topology is not encoded as ordinary inputs.
            complete = false;
        }
        nodes.insert(
            *i,
            Node {
                id,
                title: title(&object),
                kind: text(&object.class),
                x: coordinate(&object, "MaterialExpressionEditorX"),
                y: coordinate(&object, "MaterialExpressionEditorY"),
                inputs: inputs(&object, &mut complete),
            },
        );
    }
    nodes.insert(
        root_index,
        Node {
            id: "material-output".into(),
            title: "Material output".into(),
            kind: "MaterialOutput".into(),
            x: coordinate(&root, "EditorX"),
            y: coordinate(&root, "EditorY"),
            inputs: inputs(&editor, &mut complete),
        },
    );

    let mut output_slots: BTreeMap<i32, BTreeSet<i64>> = BTreeMap::new();
    let mut edges = Vec::new();
    for target in nodes.values() {
        for p in &target.inputs {
            let Some((source, slot)) = p.source else {
                continue;
            };
            let Some(origin) = nodes.get(&source).filter(|_| source != root_index) else {
                complete = false;
                continue;
            };
            if edges.len() == MAX_WIRES {
                complete = false;
                break;
            }
            let slots = output_slots.entry(source).or_default();
            if origin.inputs.len() + slots.len() >= MAX_PINS && !slots.contains(&slot) {
                complete = false;
                continue;
            }
            slots.insert(slot);
            edges.push(json!({
                "sourceNode":origin.id, "sourcePin":format!("output:{slot}"),
                "targetNode":target.id, "targetPin":format!("input:{}",p.id)
            }));
        }
    }
    let serialized: Vec<_> = nodes
        .into_iter()
        .map(|(i, n)| {
            let mut pins: Vec<_> = n
                .inputs
                .into_iter()
                .map(|p| {
                    json!({
                        "id":format!("input:{}",p.id), "name":p.name, "direction":"input",
                        "type":p.kind, "defaultValue":p.default_value
                    })
                })
                .collect();
            pins.extend(output_slots.remove(&i).into_iter().flatten().map(|slot| {
                json!({
                    "id":format!("output:{slot}"), "name":format!("Output {slot}"),
                    "direction":"output", "type":"Material output slot", "defaultValue":null
                })
            }));
            json!({ "id":n.id, "title":n.title, "kind":n.kind, "x":n.x, "y":n.y, "pins":pins })
        })
        .collect();
    let graph = json!({
        "complete":complete,
        "entries":[{ "id":"material:root","name":text(&root_export.object_name),
            "kind":"Material", "nodes":serialized,"edges":edges }]
    });
    // Leave room for the ordinary package snapshot within its total output cap.
    Some(if serde_json::to_vec(&graph).ok()?.len() <= 52 * 1024 {
        graph
    } else {
        no_graph()
    })
}

#[cfg(test)]
mod tests {
    use std::{
        collections::{BTreeMap, BTreeSet},
        path::Path,
    };

    use super::*;

    #[test]
    fn pin_saved_material_expression_connections() {
        let Ok(fixtures) = std::env::var("VERSIONLAB_TEST_UNREAL_FIXTURES") else {
            return;
        };
        let path = Path::new(&fixtures).join("M_GRT_ImportedModel.uasset");
        let package =
            Package::from_bytes(std::fs::read(path).expect("pinned MIT material fixture")).unwrap();
        let result = inspect_material_graphs(&package).expect("base material recognized");
        assert_eq!(result["complete"], true);
        let graph = &result["entries"][0];
        let nodes = graph["nodes"].as_array().unwrap();
        assert_eq!(nodes.len(), 5);
        assert!(
            nodes
                .iter()
                .any(|n| n["kind"] == "MaterialExpressionMultiply"
                    && n["x"] == -350
                    && n["y"] == 50)
        );
        let classes: BTreeMap<_, _> = nodes
            .iter()
            .map(|n| (n["id"].as_str().unwrap(), n["kind"].as_str().unwrap()))
            .collect();
        let links: BTreeSet<_> = graph["edges"]
            .as_array()
            .unwrap()
            .iter()
            .map(|e| {
                (
                    classes[e["sourceNode"].as_str().unwrap()],
                    classes[e["targetNode"].as_str().unwrap()],
                    e["sourcePin"].as_str().unwrap(),
                    e["targetPin"].as_str().unwrap(),
                )
            })
            .collect();
        assert_eq!(
            links,
            BTreeSet::from([
                (
                    "MaterialExpressionVectorParameter",
                    "MaterialExpressionMultiply",
                    "output:0",
                    "input:A"
                ),
                (
                    "MaterialExpressionTextureSampleParameter2D",
                    "MaterialExpressionMultiply",
                    "output:0",
                    "input:B"
                ),
                (
                    "MaterialExpressionMultiply",
                    "MaterialOutput",
                    "output:0",
                    "input:BaseColor"
                ),
                (
                    "MaterialExpressionScalarParameter",
                    "MaterialOutput",
                    "output:0",
                    "input:Roughness"
                ),
            ])
        );
    }
}
