// MetaSound wiring comes from the authored frontend document, not guesses based
// on the legacy editor pins or analysis of the resulting DSP.
use std::collections::{HashMap, HashSet};

use rust_uasset::{
    object::read_object, package::Package, property::Value as PropertyValue, reader::Guid,
};
use serde_json::{Value, json};

const NODE_LIMIT: usize = 128;
const PIN_LIMIT: usize = 64;
const TOTAL_PIN_LIMIT: usize = 512;
const EDGE_LIMIT: usize = 512;

fn field<'a>(value: &'a PropertyValue, name: &str) -> Option<&'a PropertyValue> {
    value.as_struct()?.get(name)
}

fn guid(value: &PropertyValue) -> Option<Guid> {
    match value {
        PropertyValue::Guid(value) if !value.is_zero() => Some(*value),
        _ => None,
    }
}

fn field_guid(value: &PropertyValue, name: &str) -> Option<Guid> {
    guid(field(value, name)?)
}

fn label(value: &PropertyValue) -> Option<&str> {
    let text = value.as_str()?;
    (!text.is_empty() && text.len() <= 180 && !text.chars().any(char::is_control)).then_some(text)
}

fn items<'a>(value: &'a PropertyValue, name: &str) -> Option<&'a [PropertyValue]> {
    field(value, name)?.as_array()
}

fn struct_named(value: &PropertyValue, expected: &str) -> bool {
    value.as_struct().is_some_and(|v| v.type_name == expected)
}

fn literal(package: &Package, value: &PropertyValue) -> Option<String> {
    let kind = field(value, "Type")?.as_str()?.rsplit("::").next()?;
    let member = match kind {
        "Boolean" => "AsBoolean",
        "Integer" => "AsInteger",
        "Float" => "AsFloat",
        "String" => "AsString",
        "UObject" => "AsUObject",
        _ => return None,
    };
    let [item] = items(value, member)? else {
        return None;
    };
    let text = match (kind, item) {
        ("Boolean", PropertyValue::Bool(v)) => v.to_string(),
        ("Integer", PropertyValue::Int(v)) => v.to_string(),
        ("Float", PropertyValue::Float(v)) if v.is_finite() => v.to_string(),
        ("String", PropertyValue::Str(v)) => v.clone(),
        ("UObject", PropertyValue::Object(0)) => "None".to_owned(),
        ("UObject", PropertyValue::Object(v)) if package.is_valid_index(*v) => {
            package.ref_string(*v)
        }
        _ => return None,
    };
    (text.len() <= 180 && !text.chars().any(char::is_control)).then_some(text)
}

fn position_index(package: &Package, asset_index: usize) -> HashMap<Guid, Option<(i32, i32)>> {
    let mut index = HashMap::new();
    // Use the serialized editor placement GUID associated by the frontend
    // document. Do not guess dimensions from an untyped struct or class ID.
    for (i, export) in package.exports.iter().enumerate() {
        if export.outer_index <= 0
            || !package.export(export.outer_index).is_some_and(|outer| {
                outer.outer_index == (asset_index + 1) as i32
                    && package.obj_name(outer.class_index) == "MetasoundEditorGraph"
            })
            || !package
                .obj_name(export.class_index)
                .starts_with("MetasoundEditorGraph")
        {
            continue;
        }
        let obj = read_object(package, i);
        if !obj.errors.is_empty() {
            continue;
        }
        let Some(id) = obj.prop("NodeGuid").and_then(guid) else {
            continue;
        };
        let coord = |key| match obj.prop(key) {
            None => Some(0), // Omitted default integer property.
            Some(v) => i32::try_from(v.as_i64()?).ok(),
        };
        let pos = coord("NodePosX").zip(coord("NodePosY"));
        index.entry(id).and_modify(|v| *v = None).or_insert(pos);
    }
    index
}

fn node_position(
    node: &PropertyValue,
    editor: &HashMap<Guid, Option<(i32, i32)>>,
) -> Option<(i32, i32)> {
    let style = field(node, "Style")?;
    let display = field(style, "Display")?;
    let PropertyValue::Map(locations) = field(display, "Locations")? else {
        return None;
    };
    let [(key, value)] = locations.as_slice() else {
        return None;
    };
    let id = guid(key)?;
    if struct_named(value, "Vector2D") {
        let axis = |name| {
            let v = field(value, name)?.as_f64()?.round();
            (v.is_finite() && v >= f64::from(i32::MIN) && v <= f64::from(i32::MAX))
                .then_some(v as i32)
        };
        return axis("X").zip(axis("Y"));
    }
    editor.get(&id).copied().flatten()
}

fn graph_class_type<'a>(doc: &'a PropertyValue, id: Guid) -> Option<&'a str> {
    let dep = items(doc, "Dependencies")?
        .iter()
        .find(|v| field_guid(v, "ID") == Some(id))?;
    let kind = label(field(field(dep, "Metadata")?, "Type")?)?;
    kind.strip_prefix("EMetasoundFrontendClassType::")
}

fn is_default_page(value: &PropertyValue) -> bool {
    matches!(field(value, "PageID"), Some(PropertyValue::Guid(id)) if id.is_zero())
}

fn default_input_literal(value: &PropertyValue) -> Option<&PropertyValue> {
    if let Some(defaults) = items(value, "Defaults") {
        let mut pages = defaults.iter().filter(|v| is_default_page(v));
        let default = pages.next()?;
        if pages.next().is_some() {
            return None;
        }
        field(default, "Literal")
    } else {
        field(value, "DefaultLiteral")
    }
}

fn capture(package: &Package, i: usize, name: &str) -> Option<(Value, bool)> {
    let obj = read_object(package, i);
    if !obj.errors.is_empty() {
        return None;
    }
    let doc = obj.prop("RootMetasoundDocument")?;
    let root = field(doc, "RootGraph")?;
    // Older documents serialize Graph; newer ones store a page array. Show the
    // actual default page and mark outputs partial if other pages exist.
    let (graph, single_page) = if let Some(pages) = items(root, "PagedGraphs") {
        let mut defaults = pages.iter().filter(|v| is_default_page(v));
        let default = defaults.next()?;
        if defaults.next().is_some() {
            return None;
        }
        (default, pages.len() == 1)
    } else {
        (field(root, "Graph")?, true)
    };
    if !struct_named(doc, "MetasoundFrontendDocument")
        || !struct_named(root, "MetasoundFrontendGraphClass")
        || !struct_named(graph, "MetasoundFrontendGraph")
    {
        return None;
    }
    let graph_id = field_guid(root, "ID")?.to_string();
    let editor = position_index(package, i);
    let raw_nodes =
        items(graph, "Nodes").or_else(|| field(graph, "Nodes").is_none().then_some(&[][..]))?;
    let raw_edges =
        items(graph, "Edges").or_else(|| field(graph, "Edges").is_none().then_some(&[][..]))?;
    let mut complete = single_page
        && raw_nodes.len() <= NODE_LIMIT
        && raw_edges.len() <= EDGE_LIMIT
        && field(doc, "Subgraphs").is_none_or(|v| v.as_array().is_some_and(|v| v.is_empty()));
    let mut nodes = Vec::new();
    let mut edges = Vec::new();
    let mut vertices = HashMap::new();
    let mut seen_nodes = HashSet::new();
    let graph_inputs = field(root, "Interface")
        .and_then(|v| items(v, "Inputs"))
        .unwrap_or_default();

    for node in raw_nodes.iter().take(NODE_LIMIT) {
        let parsed = (|| {
            let id = field_guid(node, "ID")?;
            let name = label(field(node, "Name")?)?;
            let class = field_guid(node, "ClassID")?;
            let kind = graph_class_type(doc, class).unwrap_or("MetaSound node");
            let interface = field(node, "Interface")?;
            let (x, y) =
                node_position(node, &editor).map_or((None, None), |(x, y)| (Some(x), Some(y)));
            let mut pins = Vec::new();
            let mut endpoints = HashMap::new();
            let raw_defaults = items(node, "InputLiterals").unwrap_or_default();
            for (key, direction, output) in
                [("Inputs", "input", false), ("Outputs", "output", true)]
            {
                for pin in items(interface, key)
                    .or_else(|| field(interface, key).is_none().then_some(&[][..]))?
                {
                    let vertex_id = field_guid(pin, "VertexID")?;
                    let pin_name = label(field(pin, "Name")?)?;
                    let pin_ty = label(field(pin, "TypeName")?)?;
                    if pins.len() == PIN_LIMIT
                        || vertices.len() + pins.len() == TOTAL_PIN_LIMIT
                        || endpoints.insert((id, vertex_id), output).is_some()
                    {
                        return None;
                    }
                    let default = if output && kind == "Input" {
                        graph_inputs
                            .iter()
                            .find(|p| {
                                field_guid(p, "NodeID") == Some(id)
                                    && field(p, "Name").and_then(label) == Some(pin_name)
                                    && field(p, "TypeName").and_then(label) == Some(pin_ty)
                            })
                            .and_then(default_input_literal)
                            .and_then(|v| literal(package, v))
                    } else if !output {
                        raw_defaults
                            .iter()
                            .find(|p| field_guid(p, "VertexID") == Some(vertex_id))
                            .and_then(|v| field(v, "Value"))
                            .and_then(|v| literal(package, v))
                    } else {
                        None
                    };
                    pins.push(json!({"id":vertex_id.to_string(),"name":pin_name,"direction":direction,"type":pin_ty,"defaultValue":default}));
                }
            }
            Some((
                id,
                endpoints,
                json!({"id":id.to_string(),"title":name,"kind":kind,"x":x,"y":y,"pins":pins}),
            ))
        })();
        match parsed {
            Some((id, endpoints, node)) if seen_nodes.insert(id) => {
                vertices.extend(endpoints);
                nodes.push(node);
            }
            _ => complete = false,
        }
    }
    let mut seen_edges = HashSet::new();
    for edge in raw_edges.iter().take(EDGE_LIMIT) {
        let parsed = (|| {
            let src = (
                field_guid(edge, "FromNodeID")?,
                field_guid(edge, "FromVertexID")?,
            );
            let dst = (
                field_guid(edge, "ToNodeID")?,
                field_guid(edge, "ToVertexID")?,
            );
            if vertices.get(&src) != Some(&true)
                || vertices.get(&dst) != Some(&false)
                || !seen_edges.insert((src, dst))
            {
                return None;
            }
            Some(
                json!({"sourceNode":src.0.to_string(),"sourcePin":src.1.to_string(),
                "targetNode":dst.0.to_string(),"targetPin":dst.1.to_string()}),
            )
        })();
        if let Some(edge) = parsed {
            edges.push(edge);
        } else {
            complete = false;
        }
    }
    Some((
        json!({"id":graph_id,"name":name,"kind":"MetaSound","nodes":nodes,"edges":edges}),
        complete,
    ))
}

pub(crate) fn metasound_graph(package: &Package) -> Option<Value> {
    let mut candidates = package
        .exports
        .iter()
        .enumerate()
        .filter(|(_, e)| e.is_asset && package.obj_name(e.class_index) == "MetaSoundSource");
    let (i, e) = candidates.next()?;
    let mut complete = candidates.next().is_none();
    let mut entries = Vec::new();
    if !package.uses_unversioned_properties()
        && package.exports.len() <= 256
        && e.object_name.len() <= 180
        && !e.object_name.chars().any(char::is_control)
        && let Some((graph, decoded)) = capture(package, i, &e.object_name)
    {
        complete &= decoded;
        entries.push(graph);
    } else {
        complete = false;
    }
    Some(json!({"complete":complete,"entries":entries}))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn load(dir: &std::path::Path, name: &str) -> Package {
        Package::from_bytes(std::fs::read(dir.join(name)).unwrap()).unwrap()
    }

    #[test]
    fn real_metasound_source_editor_revisions() {
        let Ok(dir) = std::env::var("VERSIONLAB_TEST_UNREAL_FIXTURES") else {
            return;
        };
        let dir = std::path::Path::new(&dir);
        let before = load(dir, "MS_HelloWorld_Before.uasset");
        let after = load(dir, "MS_HelloWorld_After.uasset");
        assert_eq!(before.summary.file_version_ue5, 1004);
        assert_eq!(after.summary.file_version_ue5, 1004);
        let before = metasound_graph(&before).unwrap();
        let after = metasound_graph(&after).unwrap();
        let graph = |data: Value| {
            assert_eq!(data["complete"], true);
            let [graph] = data["entries"].as_array().unwrap().as_slice() else {
                panic!()
            };
            assert_eq!(graph["id"], "33FE1A4544FDB87C03EB77A7A4DF62D2");
            assert_eq!(graph["nodes"].as_array().unwrap().len(), 8);
            assert_eq!(graph["edges"].as_array().unwrap().len(), 6);
            graph.clone()
        };
        let before = graph(before);
        let after = graph(after);
        assert_eq!(before["edges"], after["edges"]);
        assert!(before["edges"].as_array().unwrap().contains(&json!({
            "sourceNode":"DA8967C24DA2784739B2EE97127ADD5C",
            "sourcePin":"3B1CF22C46EE91182649D0B1541AD4C6",
            "targetNode":"B2E3904C41EEF41BD2C25D93777A010F",
            "targetPin":"F6DBB75A4E6EFC27922465B2F010944A"
        })));
        let old = before["nodes"].as_array().unwrap();
        let new = after["nodes"].as_array().unwrap();
        let moved: Vec<_> = old
            .iter()
            .zip(new)
            .filter(|(a, b)| {
                assert_eq!(a["id"], b["id"]);
                assert_eq!(a["pins"], b["pins"]);
                (a["x"] != b["x"]) || (a["y"] != b["y"])
            })
            .collect();
        assert_eq!(moved.len(), 3);
        assert_eq!(moved[0].0["title"], "UE.Source.OnPlay");
        assert_eq!(
            (&moved[0].0["x"], &moved[0].0["y"]),
            (&json!(224), &json!(-480))
        );
        assert_eq!(
            (&moved[0].1["x"], &moved[0].1["y"]),
            (&json!(160), &json!(-384))
        );
        assert!(old.iter().any(|node| {
            node["title"] == "Frequency"
                && node["pins"]
                    .as_array()
                    .unwrap()
                    .iter()
                    .any(|pin| pin["defaultValue"] == "428.01056")
        }));
    }

    #[test]
    fn real_metasound_source_default_page_ue58() {
        let Ok(dir) = std::env::var("VERSIONLAB_TEST_UNREAL_FIXTURES") else {
            return;
        };
        let package = load(std::path::Path::new(&dir), "MS_VolumeNode_UE58.uasset");
        assert_eq!(package.summary.file_version_ue5, 1018);
        let data = metasound_graph(&package).unwrap();
        assert_eq!(data["complete"], true);
        let [graph] = data["entries"].as_array().unwrap().as_slice() else {
            panic!()
        };
        assert_eq!(graph["nodes"].as_array().unwrap().len(), 7);
        assert_eq!(graph["edges"].as_array().unwrap().len(), 5);
        assert!(graph["edges"].as_array().unwrap().contains(&json!({
            "sourceNode":"5DAAABCE452D803F0F89D5A8BE9F6A50",
            "sourcePin":"A88F113B960A0731A09EE5CF9885B330",
            "targetNode":"BB271B424F69AEE25A601EB81801C06E",
            "targetPin":"79A1247B4AA522C1EF11D58A7D627AC1"
        })));
        assert!(
            graph["nodes"]
                .as_array()
                .unwrap()
                .iter()
                .any(|node| node["title"] == "Volume" && node["x"] == 352 && node["y"] == -288)
        );
        assert!(graph["nodes"].as_array().unwrap().iter().any(|node| {
            node["title"] == "Input"
                && node["pins"]
                    .as_array()
                    .unwrap()
                    .iter()
                    .any(|pin| pin["defaultValue"] == "0.5")
        }));
    }
}
