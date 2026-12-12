// Graph snapshots use actual tagged UObject properties and native EdGraphPin records.
// They do not load classes from another package, execute Blueprint code, or reconstruct bytecode.
use std::collections::{BTreeMap, BTreeSet};

use rust_uasset::{
    graph::{Pin, PinRef, pins_are_native},
    object::{Extra, Object, read_object},
    package::Package,
    property::Value as PropertyValue,
};
use serde_json::{Value, json};

const MAX_GRAPHS: usize = 24;
const MAX_NODES: usize = 256;
const MAX_PINS_PER_NODE: usize = 64;
const MAX_PINS: usize = 512;
const MAX_EDGES: usize = 768;
const MAX_LINK_REFERENCES: usize = 2_048;
const MAX_GRAPH_BYTES: usize = 96 * 1024;
const MAX_EXPORTS: usize = 8_192;
const MAX_OBJECT_BYTES: usize = 128 * 1024;

fn safe_text(value: &str, max: usize) -> Option<&str> {
    (value.len() <= max && !value.chars().any(char::is_control)).then_some(value)
}

fn object_in_bounds(package: &Package, index: i32) -> Option<Object> {
    let export = package
        .exports
        .get(usize::try_from(index.checked_sub(1)?).ok()?)?;
    let start = usize::try_from(export.serial_offset).ok()?;
    let size = usize::try_from(export.serial_size).ok()?;
    if size == 0
        || size > MAX_OBJECT_BYTES
        || start.checked_add(size)? > package.data.len()
        || export.script_serialization_start_offset < 0
        || export.script_serialization_end_offset < export.script_serialization_start_offset
        || export.script_serialization_end_offset > export.serial_size
    {
        return None;
    }
    Some(read_object(package, index as usize - 1))
}

fn stored_guid(object: &Object, key: &str) -> Option<String> {
    match object.prop(key) {
        Some(PropertyValue::Guid(guid)) if !guid.is_zero() => Some(guid.to_string()),
        _ => None,
    }
}

fn object_id(package: &Package, object: &Object, key: &str) -> Option<String> {
    if let Some(guid) = stored_guid(object, key) {
        return Some(guid);
    }
    let path = package.export_rel_path(object.index);
    if path.is_empty() || path.contains('<') {
        return None;
    }
    Some(format!("export:{}", safe_text(&path, 145)?))
}

fn graph_kind(package: &Package, graph: &Object) -> Option<&'static str> {
    let schema = graph
        .prop("Schema")
        .and_then(PropertyValue::as_object)
        .map(|index| package.obj_name(index));
    let mut owner_class = None;
    let mut index = graph.index;
    for _ in 0..32 {
        let export = package.exports.get(index as usize - 1)?;
        index = export.outer_index;
        if index <= 0 {
            break;
        }
        match package.class_name(index).as_str() {
            "AnimBlueprint" => {
                owner_class = Some("Animation");
                break;
            }
            "WidgetBlueprint" | "EditorUtilityWidgetBlueprint" => {
                owner_class = Some("Widget Blueprint");
                break;
            }
            "Blueprint" | "LevelScriptBlueprint" | "EditorUtilityBlueprint" => {
                owner_class = Some("Blueprint");
                break;
            }
            _ => (),
        }
    }
    match (graph.class.as_str(), schema.as_deref(), owner_class) {
        // Verify the specialized graph's stored schema and source asset, not
        // graph naming conventions, compiled pose expressions or reflected classes.
        ("AnimationGraph", Some("AnimationGraphSchema"), Some("Animation")) => Some("Animation"),
        ("EdGraph", Some("EdGraphSchema_K2"), Some("Widget Blueprint")) => Some("Widget Blueprint"),
        ("EdGraph", Some("EdGraphSchema_K2"), _) => Some("Blueprint"),
        ("EdGraph", None, Some("Widget Blueprint")) => Some("Widget Blueprint"),
        ("EdGraph", None, Some("Blueprint" | "Animation")) => Some("Blueprint"),
        _ => None,
    }
}

fn member_name<'a>(node: &'a Object, key: &str) -> Option<&'a str> {
    node.prop(key)?
        .as_struct()?
        .get("MemberName")?
        .as_str()
        .filter(|name| !name.is_empty() && *name != "None")
}

fn node_title(node: &Object) -> String {
    let member = |key| member_name(node, key);
    let custom = || {
        node.prop("CustomFunctionName")
            .and_then(PropertyValue::as_str)
            .filter(|name| !name.is_empty() && *name != "None")
    };
    let label = match node.class.as_str() {
        "K2Node_Event" => custom()
            .or_else(|| member("EventReference"))
            .map(|name| format!("Event {name}")),
        "K2Node_CustomEvent" => custom().map(|name| format!("Custom Event {name}")),
        "K2Node_CallFunction" => member("FunctionReference").map(|name| format!("Call {name}")),
        "K2Node_CallParentFunction" => {
            member("FunctionReference").map(|name| format!("Call Parent {name}"))
        }
        "K2Node_VariableGet" => member("VariableReference").map(|name| format!("Get {name}")),
        "K2Node_VariableSet" => member("VariableReference").map(|name| format!("Set {name}")),
        "K2Node_FunctionEntry" => Some("Function Entry".into()),
        "K2Node_FunctionResult" => Some("Return".into()),
        "K2Node_IfThenElse" => Some("Branch".into()),
        "K2Node_ExecutionSequence" => Some("Sequence".into()),
        "K2Node_Knot" => Some("Reroute".into()),
        "EdGraphNode_Comment" => node
            .prop("NodeComment")
            .and_then(PropertyValue::as_str)
            .filter(|comment| !comment.is_empty())
            .map(str::to_owned),
        _ => member("FunctionReference").map(|name| format!("Call {name}")),
    };
    label.unwrap_or_else(|| {
        node.class
            .strip_prefix("K2Node_")
            .or_else(|| node.class.strip_prefix("AnimGraphNode_"))
            .unwrap_or(&node.class)
            .to_owned()
    })
}

fn position(node: &Object, key: &str) -> Option<i32> {
    match node.prop(key) {
        Some(value) => i32::try_from(value.as_i64()?)
            .ok()
            .filter(|n| n.unsigned_abs() <= 1_000_000),
        // EdGraphNode coordinates are tagged integers with a default of zero.
        None if node.errors.is_empty() => Some(0),
        None => None,
    }
}

struct Budget {
    nodes: usize,
    pins: usize,
    edges: usize,
    link_references: usize,
    bytes: usize,
}

impl Budget {
    fn keep(&mut self, value: &Value) -> bool {
        // Reserve one delimiter for JSON arrays. The remaining package metadata
        // is carried separately in the existing envelope.
        let size = serde_json::to_vec(value).map_or(MAX_GRAPH_BYTES, |value| value.len() + 1);
        if self.bytes + size > MAX_GRAPH_BYTES {
            return false;
        }
        self.bytes += size;
        true
    }
}

fn pin_json(package: &Package, pin: &Pin) -> Option<Value> {
    let direction = match pin.direction {
        0 => "input",
        1 => "output",
        _ => return None,
    };
    if pin.id.is_zero() || pin.pin_type.category.is_empty() || pin.pin_type.container > 3 {
        return None;
    }
    let kind = pin.pin_type.display(package);
    let default_value = pin.default_display(package);
    let default_value = match default_value.as_deref() {
        Some(value) => Some(safe_text(value, 240)?),
        None => None,
    };
    Some(json!({
        "id": pin.id.to_string(),
        "name": safe_text(&pin.name, 140)?,
        "direction": direction,
        "type": safe_text(&kind, 180)?,
        "defaultValue": default_value,
    }))
}

fn graph_json(
    package: &Package,
    graph: &Object,
    kind: &str,
    budget: &mut Budget,
    complete: &mut bool,
) -> Option<(String, Value)> {
    let id = object_id(package, graph, "GraphGuid")?;
    let name = safe_text(&package.exports[graph.index as usize - 1].object_name, 140)?;
    let header = json!({"id": &id, "name":name, "kind":kind, "nodes":[], "edges":[]});
    if !budget.keep(&header) {
        return None;
    }
    let authored = match graph.prop("Nodes") {
        Some(PropertyValue::Array(values)) => values.as_slice(),
        // An empty TArray is omitted when it matches the class default.
        None if graph.errors.is_empty()
            && !package.exports.iter().any(|e| {
                e.outer_index == graph.index && package.obj_name(e.class_index).contains("Node")
            }) =>
        {
            &[]
        }
        _ => {
            *complete = false;
            &[]
        }
    };
    let mut nodes = Vec::new();
    let mut raw_nodes = BTreeMap::<i32, (String, BTreeMap<String, (u8, Vec<PinRef>)>)>::new();
    let mut node_ids = BTreeSet::new();
    for reference in authored {
        if budget.nodes == MAX_NODES || budget.pins == MAX_PINS {
            *complete = false;
            break;
        }
        let Some(index) = reference.as_object().filter(|i| *i > 0) else {
            if reference.as_object() != Some(0) {
                *complete = false;
            }
            continue;
        };
        if raw_nodes.contains_key(&index)
            || package
                .exports
                .get(index as usize - 1)
                .is_none_or(|item| item.outer_index != graph.index)
        {
            *complete = false;
            continue;
        }
        let Some(node) = object_in_bounds(package, index) else {
            *complete = false;
            continue;
        };
        if !node.errors.is_empty()
            || !node
                .extras
                .iter()
                .any(|extra| matches!(extra, Extra::Pins(_)))
        {
            *complete = false;
        }
        let Some(node_id) =
            object_id(package, &node, "NodeGuid").filter(|id| node_ids.insert(id.clone()))
        else {
            *complete = false;
            continue;
        };
        let Some(kind) = safe_text(&node.class, 140) else {
            *complete = false;
            continue;
        };
        let title = node_title(&node);
        let title = safe_text(&title, 160).unwrap_or_else(|| {
            *complete = false;
            kind
        });
        let x = position(&node, "NodePosX");
        let y = position(&node, "NodePosY");
        if x.is_none() || y.is_none() {
            *complete = false;
        }
        let mut pins = Vec::new();
        let mut pin_table = BTreeMap::new();
        for pin in node.pins() {
            if pins.len() == MAX_PINS_PER_NODE || budget.pins + pins.len() == MAX_PINS {
                *complete = false;
                break;
            }
            let pin_id = pin.id.to_string();
            let value = pin_json(package, pin);
            if pin.owning_node != index || pin_table.contains_key(&pin_id) || value.is_none() {
                *complete = false;
                continue;
            }
            let kept_links = pin
                .linked_to
                .len()
                .min(MAX_LINK_REFERENCES - budget.link_references);
            if kept_links != pin.linked_to.len() {
                *complete = false;
            }
            budget.link_references += kept_links;
            pin_table.insert(
                pin_id,
                (pin.direction, pin.linked_to[..kept_links].to_vec()),
            );
            pins.push(value?);
        }
        let value =
            json!({"id": &node_id, "title": title, "kind": kind, "x": x, "y": y, "pins": pins});
        if !budget.keep(&value) {
            *complete = false;
            break;
        }
        budget.nodes += 1;
        budget.pins += pin_table.len();
        nodes.push(value);
        raw_nodes.insert(index, (node_id, pin_table));
    }

    let mut edges = Vec::new();
    let mut endpoints = BTreeSet::new();
    'edges: for (node_id, pins) in raw_nodes.values() {
        for (pin_id, (direction, links)) in pins {
            for linked in links {
                let Some((peer_id, peer_pins)) = raw_nodes.get(&linked.node) else {
                    *complete = false;
                    continue;
                };
                let linked_id = linked.pin.to_string();
                let pair = match (direction, peer_pins.get(&linked_id)) {
                    (1, Some((0, _))) => (node_id, pin_id, peer_id, &linked_id),
                    (0, Some((1, _))) => (peer_id, &linked_id, node_id, pin_id),
                    _ => {
                        *complete = false;
                        continue;
                    }
                };
                let (source_node, source_pin, target_node, target_pin) = pair;
                if !endpoints.insert((
                    source_node.clone(),
                    source_pin.clone(),
                    target_node.clone(),
                    target_pin.clone(),
                )) {
                    continue;
                }
                let edge = json!({
                    "sourceNode":source_node, "sourcePin":source_pin,
                    "targetNode":target_node, "targetPin":target_pin,
                });
                if budget.edges == MAX_EDGES || !budget.keep(&edge) {
                    *complete = false;
                    break 'edges;
                }
                edges.push(edge);
                budget.edges += 1;
            }
        }
    }
    Some((
        id.clone(),
        json!({"id":id, "name":name, "kind":kind, "nodes":nodes, "edges":edges}),
    ))
}

pub(super) fn inspect_graphs(package: &Package) -> Value {
    let mut complete = package.exports.len() <= MAX_EXPORTS;
    let mut entries = Vec::new();
    let mut graph_ids = BTreeSet::new();
    let mut budget = Budget {
        nodes: 0,
        pins: 0,
        edges: 0,
        link_references: 0,
        bytes: 0,
    };
    if package.uses_unversioned_properties()
        || package.is_filter_editor_only()
        || !pins_are_native(package)
    {
        return json!({"complete":false, "entries":entries});
    }
    for (i, export) in package.exports.iter().take(MAX_EXPORTS).enumerate() {
        let class = package.obj_name(export.class_index);
        if matches!(
            class.as_str(),
            "AnimationStateMachineGraph" | "AnimationStateGraph" | "AnimationTransitionGraph"
        ) {
            // Plain K2 event/function graphs in an animation Blueprint may be
            // readable, but their presence is not evidence of pose/state coverage.
            complete = false;
        }
        if !matches!(class.as_str(), "EdGraph" | "AnimationGraph") {
            continue;
        }
        let Some(graph) = object_in_bounds(package, i as i32 + 1) else {
            complete = false;
            continue;
        };
        let Some(kind) = graph_kind(package, &graph) else {
            if class == "AnimationGraph" {
                complete = false;
            }
            continue;
        };
        if entries.len() == MAX_GRAPHS {
            complete = false;
            break;
        }
        if !graph.errors.is_empty() {
            complete = false;
        }
        let Some((id, value)) = graph_json(package, &graph, kind, &mut budget, &mut complete)
        else {
            complete = false;
            continue;
        };
        if !graph_ids.insert(id) {
            complete = false;
            continue;
        }
        entries.push(value);
    }
    json!({"complete":complete, "entries":entries})
}

#[cfg(test)]
mod tests {
    use super::{BTreeSet, Value};

    fn fixture(path: &str) -> Option<Vec<u8>> {
        let root = std::env::var_os("VERSIONLAB_TEST_UNREAL_FIXTURES")?;
        Some(
            std::fs::read(std::path::PathBuf::from(root).join(path))
                .expect("verified Unreal fixture"),
        )
    }

    fn event_graph(snapshot: &Value) -> &Value {
        snapshot["graphs"]["entries"]
            .as_array()
            .unwrap()
            .iter()
            .find(|graph| graph["name"] == "EventGraph")
            .expect("authored EventGraph")
    }

    fn endpoint_check(graph: &Value) {
        let nodes = graph["nodes"].as_array().unwrap();
        let lookup = |id: &Value, pin_id: &Value| {
            nodes.iter().find(|node| &node["id"] == id).unwrap()["pins"]
                .as_array()
                .unwrap()
                .iter()
                .find(|pin| &pin["id"] == pin_id)
                .unwrap()
        };
        for edge in graph["edges"].as_array().unwrap() {
            assert_eq!(
                lookup(&edge["sourceNode"], &edge["sourcePin"])["direction"],
                "output"
            );
            assert_eq!(
                lookup(&edge["targetNode"], &edge["targetPin"])["direction"],
                "input"
            );
        }
    }

    #[test]
    fn reads_real_native_blueprint_wires_when_requested() {
        let Some(input) = fixture("BP_BrushBaker.uasset") else {
            return;
        };
        let metadata = crate::inspect(input.clone(), false, false).unwrap();
        assert!(metadata.get("graphs").is_none());
        let snapshot = crate::inspect(input, false, true).unwrap();
        assert_eq!(snapshot["savedBy"], "5.8.2");
        assert_eq!(snapshot["graphs"]["complete"], true);
        let graph = event_graph(&snapshot);
        assert_eq!(graph["id"], "85DEBF9549DDDA32A9D4F4BCAC7C068A");
        assert_eq!(graph["nodes"].as_array().unwrap().len(), 9);
        assert_eq!(graph["edges"].as_array().unwrap().len(), 7);
        endpoint_check(graph);
        let bake = graph["nodes"]
            .as_array()
            .unwrap()
            .iter()
            .find(|node| node["title"] == "Custom Event BakeTexture")
            .unwrap();
        assert_eq!(bake["id"], "9CE2B59546F4834BE4078F8CC381D420");
        assert_eq!(
            (bake["x"].as_i64(), bake["y"].as_i64()),
            (Some(-480), Some(48))
        );
        assert!(
            graph["edges"]
                .as_array()
                .unwrap()
                .iter()
                .any(|edge| edge["sourceNode"] == bake["id"]
                    && edge["sourcePin"] == "5E8C0BEB4196A4F8A719EAB4BF11B5CF"
                    && edge["targetPin"] == "8E9938D742882082607663840D71411D")
        );
    }

    #[test]
    fn compares_stable_pin_defaults_in_complete_revisions() {
        let Some(before) = fixture("BP_BrushBaker_Before.uasset") else {
            return;
        };
        let after = fixture("BP_BrushBaker.uasset").unwrap();
        let before = crate::inspect(before, false, true).unwrap();
        let after = crate::inspect(after, false, true).unwrap();
        assert_eq!(before["savedBy"], "5.7.1");
        assert_eq!(after["savedBy"], "5.8.2");
        assert_eq!(before["graphs"]["complete"], true);
        assert_eq!(after["graphs"]["complete"], true);
        let (base, head) = (event_graph(&before), event_graph(&after));
        assert_eq!(base["id"], head["id"]);
        assert_eq!(base["edges"], head["edges"]);
        let parent_default = |graph: &Value| {
            graph["nodes"]
                .as_array()
                .unwrap()
                .iter()
                .flat_map(|node| node["pins"].as_array().unwrap())
                .find(|pin| pin["id"] == "DF8A1D6F4F41C3900BB14BA1ED4F5999")
                .unwrap()["defaultValue"]
                .clone()
        };
        assert_eq!(
            parent_default(base),
            "/Game/TerraDyne/Materials/Tools/M_Gen_Brushes.M_Gen_Brushes"
        );
        assert!(parent_default(head).is_null());
    }

    #[test]
    fn reads_widget_blueprint_event_and_function_links() {
        let Some(input) = fixture("WB_RadialSlider.uasset") else {
            return;
        };
        let snapshot = crate::inspect(input, false, true).unwrap();
        assert_eq!(snapshot["savedBy"], "5.0.3");
        assert_eq!(snapshot["graphs"]["complete"], true);
        let graph = event_graph(&snapshot);
        assert_eq!(graph["kind"], "Widget Blueprint");
        assert_eq!(graph["id"], "A906DA7640EE08709AD9D2A720E68BFF");
        assert_eq!(graph["nodes"].as_array().unwrap().len(), 5);
        assert_eq!(graph["edges"].as_array().unwrap().len(), 2);
        assert!(
            graph["edges"]
                .as_array()
                .unwrap()
                .iter()
                .any(
                    |edge| edge["sourcePin"] == "A2BBDBAE49C314FBD0FCB78CAFAED02C"
                        && edge["targetPin"] == "17FA85044F8897C34F1AACABB26F5060"
                )
        );
        for graph in snapshot["graphs"]["entries"].as_array().unwrap() {
            endpoint_check(graph);
        }
    }

    #[test]
    fn reads_exact_animation_pose_links_without_simulating_the_graph() {
        let Some(input) = fixture("ABP_01_01_RootBone.uasset") else {
            return;
        };
        let snapshot = crate::inspect(input, false, true).unwrap();
        assert_eq!(snapshot["savedBy"], "5.8.4");
        assert_eq!(snapshot["graphs"]["complete"], true);
        let graph = snapshot["graphs"]["entries"]
            .as_array()
            .unwrap()
            .iter()
            .find(|graph| graph["name"] == "AnimGraph")
            .expect("authored AnimGraph");
        assert_eq!(graph["kind"], "Animation");
        assert_eq!(graph["id"], "9F36274C43A8705A14C7C0AA6E2B1E7F");
        assert_eq!(graph["nodes"].as_array().unwrap().len(), 6);
        assert_eq!(graph["edges"].as_array().unwrap().len(), 4);
        assert!(
            graph["edges"]
                .as_array()
                .unwrap()
                .iter()
                .any(
                    |edge| edge["sourceNode"] == "8E717045406FC5AFD82340AF1607493B"
                        && edge["sourcePin"] == "6B57044C414F4AD2667287A7BD0C15E4"
                        && edge["targetNode"] == "A86372EC486DE3F3A83A5797A39E97B9"
                        && edge["targetPin"] == "E9570177434CAACF0E340DBDEF9B767D"
                )
        );
        endpoint_check(graph);
    }

    #[test]
    fn preserves_native_ids_across_real_revisions_without_imputing_missing_records() {
        let Some(before) = fixture("BP_BenchMarkSwapper_Before.uasset") else {
            return;
        };
        let after = fixture("BP_BenchMarkSwapper.uasset").unwrap();
        let before = crate::inspect(before, false, true).unwrap();
        let after = crate::inspect(after, false, true).unwrap();
        assert_eq!(before["graphs"]["complete"], false);
        assert_eq!(after["graphs"]["complete"], false);
        let (base, head) = (event_graph(&before), event_graph(&after));
        assert_eq!(base["id"], head["id"]);
        endpoint_check(base);
        endpoint_check(head);
        let ids = |graph: &Value| {
            graph["nodes"]
                .as_array()
                .unwrap()
                .iter()
                .map(|node| node["id"].as_str().unwrap().to_owned())
                .collect::<BTreeSet<_>>()
        };
        let (base_ids, head_ids) = (ids(base), ids(head));
        assert_eq!(base_ids.intersection(&head_ids).count(), 38);
        assert_eq!(base_ids.difference(&head_ids).count(), 6);
        assert_eq!(head_ids.difference(&base_ids).count(), 16);
        assert_ne!(base["edges"], head["edges"]);
    }
}
