// Read authored UMG structure, not the generated class copy or rendered layout.
use std::collections::BTreeSet;

use rust_uasset::{
    object::{Object, read_object},
    package::Package,
    property::Value as PropertyValue,
};
use serde_json::{Value, json};

const MAX_EXPORTS: usize = 8_192;
const MAX_OBJECT_BYTES: usize = 128 * 1024;
const MAX_NODES: usize = 128;
const MAX_DEPTH: usize = 16;
const MAX_SLOT_REFS: usize = 256;

fn owned_object(package: &Package, index: i32, owner: i32) -> Option<Object> {
    let export_index = usize::try_from(index.checked_sub(1)?).ok()?;
    let export = package.exports.get(export_index)?;
    let start = usize::try_from(export.serial_offset).ok()?;
    let size = usize::try_from(export.serial_size).ok()?;
    if export.outer_index != owner
        || size == 0
        || size > MAX_OBJECT_BYTES
        || start.checked_add(size)? > package.data.len()
        || export.script_serialization_start_offset < 0
        || export.script_serialization_end_offset < export.script_serialization_start_offset
        || export.script_serialization_end_offset > export.serial_size
    {
        return None;
    }
    let object = read_object(package, export_index);
    object.errors.is_empty().then_some(object)
}

fn safe_name(value: &str) -> bool {
    !value.is_empty() && value.len() <= 120 && !value.chars().any(char::is_control)
}

struct Hierarchy<'a> {
    package: &'a Package,
    tree: i32,
    seen: BTreeSet<i32>,
    seen_slots: BTreeSet<i32>,
    entries: Vec<Value>,
    complete: bool,
}

impl Hierarchy<'_> {
    fn visit(
        &mut self,
        index: i32,
        parent: Option<i32>,
        slot: Option<(&str, i32)>,
        depth: usize,
    ) -> Option<()> {
        if depth >= MAX_DEPTH || self.entries.len() >= MAX_NODES || !self.seen.insert(index) {
            return None;
        }
        let widget = owned_object(self.package, index, self.tree)?;
        if let Some((_, slot_id)) = slot {
            if widget.prop("Slot").is_some_and(|value| value.as_object() != Some(slot_id)) {
                return None;
            }
        }
        let name = &self.package.exports[index as usize - 1].object_name;
        if !safe_name(name) || !safe_name(&widget.class) {
            return None;
        }
        self.entries.push(json!({
            "id": index,
            "parent": parent,
            "name": name,
            "class": widget.class,
            "slotClass": slot.map(|(class, _)| class),
        }));
        if let Some(slots) = widget.prop("Slots") {
            let PropertyValue::Array(slots) = slots else {
                return None;
            };
            for slot in slots.iter().take(MAX_NODES) {
                if self.entries.len() >= MAX_NODES || self.seen_slots.len() >= MAX_SLOT_REFS {
                    self.complete = false;
                    break;
                }
                let child = slot.as_object()
                    .filter(|reference| self.seen_slots.insert(*reference))
                    .and_then(|reference| owned_object(self.package, reference, index))
                    .filter(|slot| safe_name(&slot.class))
                    .and_then(|slot| {
                        let content = slot.prop("Content")?.as_object()?;
                        // If serialized, Parent must agree with the owning panel.
                        if slot.prop("Parent").is_some_and(|owner| owner.as_object() != Some(index)) {
                            return None;
                        }
                        Some((content, slot.class, slot.index))
                    });
                if let Some((content, class, slot_id)) = child {
                    if self.visit(content, Some(index), Some((&class, slot_id)), depth + 1).is_none() {
                        self.complete = false;
                    }
                } else {
                    self.complete = false;
                }
            }
            if slots.len() > MAX_NODES {
                self.complete = false;
            }
        }
        Some(())
    }
}

pub(crate) fn inspect_widget_tree(package: &Package) -> Option<Value> {
    if package.uses_unversioned_properties() || package.exports.len() > MAX_EXPORTS {
        return None;
    }
    let mut blueprints = package.exports.iter().enumerate().filter(|(_, e)| {
        e.outer_index == 0 && e.is_asset && package.obj_name(e.class_index) == "WidgetBlueprint"
    });
    let (index, _) = blueprints.next()?;
    if blueprints.next().is_some() {
        return None;
    }
    let blueprint = owned_object(package, index as i32 + 1, 0)?;
    let tree_id = blueprint.prop("WidgetTree")?.as_object()?;
    let tree = owned_object(package, tree_id, blueprint.index)?;
    if tree.class != "WidgetTree" {
        return None;
    }
    let root = tree.prop("RootWidget")?.as_object()?;
    let mut hierarchy = Hierarchy {
        package,
        tree: tree.index,
        seen: BTreeSet::new(),
        seen_slots: BTreeSet::new(),
        entries: Vec::new(),
        complete: true,
    };
    let complete = hierarchy.visit(root, None, None, 0).is_some()
        && hierarchy.complete
        && match tree.prop("AllWidgets") {
            Some(PropertyValue::Array(widgets)) if widgets.len() <= MAX_NODES => {
                let listed: Option<BTreeSet<_>> = widgets.iter().map(PropertyValue::as_object).collect();
                listed.as_ref() == Some(&hierarchy.seen)
            }
            Some(_) => false,
            None => true,
        };
    if hierarchy.entries.is_empty() {
        return None;
    }
    Some(json!({ "complete": complete, "entries": hierarchy.entries }))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fixture(name: &str) -> Option<Package> {
        let root = std::env::var_os("VERSIONLAB_TEST_UNREAL_FIXTURES")?;
        let contents = std::fs::read(std::path::Path::new(&root).join(name)).expect("verified UMG fixture");
        Some(Package::from_bytes(contents).expect("read real UMG fixture"))
    }

    #[test]
    fn reads_authored_ue50_canvas_and_nested_panel_slots_in_saved_order() {
        let Some(package) = fixture("TackPlayer_HUD.uasset") else { return };
        let result = inspect_widget_tree(&package).expect("authored hierarchy");
        assert_eq!(result["complete"], true);
        let entries = result["entries"].as_array().unwrap();
        assert_eq!(entries.len(), 15);
        assert_eq!(entries[0], json!({
            "id": 1, "parent": null, "name": "CanvasPanel_33", "class": "CanvasPanel", "slotClass": null
        }));
        assert_eq!(entries[1]["name"], "WB_RadialSlider");
        assert_eq!(entries[1]["slotClass"], "CanvasPanelSlot");
        assert_eq!(entries[2]["name"], "HorizontalBox_0");
        assert_eq!(entries[2]["parent"], entries[0]["id"]);
        assert_eq!(entries[3]["name"], "WB_VolumeSlider_1");
        assert_eq!(entries[4]["name"], "WB_VolumeSlider_2");
        assert_eq!(entries[3]["parent"], entries[2]["id"]);
        assert_eq!(entries[3]["slotClass"], "HorizontalBoxSlot");
    }

    #[test]
    fn refuses_a_widget_wrongly_owned_by_the_generated_tree() {
        let Some(mut package) = fixture("TackPlayer_HUD.uasset") else { return };
        package.exports[82].outer_index = 112;
        let result = inspect_widget_tree(&package).expect("remaining authored hierarchy");
        assert_eq!(result["complete"], false);
        let entries = result["entries"].as_array().unwrap();
        assert_eq!(entries.len(), 14);
        assert!(entries.iter().all(|entry| entry["name"] != "WB_RadialSlider"));
    }

    #[test]
    fn does_not_infer_a_hierarchy_from_an_ordinary_blueprint() {
        let Some(package) = fixture("BP_GRTManager.uasset") else { return };
        assert!(inspect_widget_tree(&package).is_none());
    }
}
