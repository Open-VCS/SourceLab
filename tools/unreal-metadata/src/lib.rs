// Small SourceLab ABI around the pinned rust-uasset package-header parser.
// No filesystem, object deserialization, imports, or network functionality.
use std::sync::Mutex;

use rust_uasset::package::{PKG_COOKED, Package};
use serde_json::{Value, json};

const INPUT_LIMIT: usize = 4 * 1024 * 1024;
const OUTPUT_LIMIT: usize = 128 * 1024;
const ROW_LIMIT: usize = 64;

static INPUT: Mutex<Vec<u8>> = Mutex::new(Vec::new());
static OUTPUT: Mutex<Vec<u8>> = Mutex::new(Vec::new());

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

fn inspect(input: Vec<u8>) -> Option<Value> {
    let package = Package::from_bytes(input).ok()?;
    let summary = &package.summary;
    let version = &summary.saved_by;
    if summary.unversioned || summary.package_flags & PKG_COOKED != 0 || summary.compression_flags != 0 {
        return None;
    }
    let saved_by = match (version.major, version.minor, summary.file_version_ue5) {
        (5, 1, 1008) | (5, 4, 1012) | (5, 6, 1017) | (5, 7, 1018) => {
            Some(format!("{}.{}.{}", version.major, version.minor, version.patch))
        }
        (0, 0, 1018) if version.patch == 0 && version.changelist == 0 && version.branch.is_empty() => None,
        _ => return None,
    };
    let imports: Vec<_> = package.imports.iter().take(ROW_LIMIT)
        .map(|p| json!({ "name":text(&p.object_name), "class":text(&p.class_name), "package":text(&p.package_name) })).collect();
    let exports: Vec<_> = package.exports.iter().take(ROW_LIMIT)
        .map(|p| json!({ "name":text(&p.object_name), "class":text(&package.obj_name(p.class_index)) })).collect();
    Some(json!({
        "savedBy":saved_by,
        "packageName":text(&summary.package_name),
        "objectVersion":summary.file_version_ue5,
        "nameCount":package.names.len(),
        "importCount":package.imports.len(),
        "exportCount":package.exports.len(),
        "imports":imports,
        "exports":exports,
    }))
}

#[unsafe(no_mangle)]
pub extern "C" fn inspect_package() -> u32 {
    let input = std::mem::take(&mut *INPUT.lock().unwrap());
    let bytes = inspect(input).and_then(|value| serde_json::to_vec(&value).ok()).unwrap_or_default();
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
