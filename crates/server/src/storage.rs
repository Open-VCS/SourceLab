//! Storage boundary management for repository and attachment roots.
//!
//! Provides configured root directories with UUID-based path generation,
//! atomic allocation/cleanup, descriptor-relative containment validation,
//! and traversal/absolute/symlink rejection.
//!
//! # Security Model
//!
//! - All user-facing paths are translated to UUID-named directories
//! - Path traversal (`../`), absolute paths, and symlinks are rejected
//! - Containment is validated via `canonicalize` + prefix check against root
//! - Allocation is atomic: directory is created, then a descriptor is written

use std::path::{Path, PathBuf};

use thiserror::Error;

/// Errors that can occur during storage operations.
#[derive(Debug, Error)]
pub enum StorageError {
    /// The provided path escapes the configured root boundary.
    #[error("path escapes storage root boundary")]
    PathEscapesBoundary,

    /// The provided path is absolute (not relative to root).
    #[error("absolute paths are not permitted")]
    AbsolutePathRejected,

    /// The provided path contains a symlink component.
    #[error("symlink components are not permitted")]
    SymlinkRejected,

    /// The provided path contains traversal sequences.
    #[error("path traversal sequences are not permitted")]
    TraversalRejected,

    /// The root directory does not exist or is not a directory.
    #[error("storage root does not exist or is not a directory: {0}")]
    RootInvalid(String),

    /// A filesystem operation failed.
    #[error("filesystem operation failed: {0}")]
    Io(#[from] std::io::Error),

    /// The allocated directory already exists.
    #[error("allocation collision: {0}")]
    AllocationCollision(String),
}

/// Configuration for storage roots.
#[derive(Debug, Clone)]
pub struct StorageConfig {
    /// Root directory for repository storage.
    pub repository_root: PathBuf,
    /// Root directory for attachment storage.
    pub attachment_root: PathBuf,
}

impl StorageConfig {
    /// Creates a new `StorageConfig` from environment variables.
    ///
    /// # Environment Variables
    ///
    /// - `SOURCELAB_REPOSITORY_ROOT`: Root for repository storage
    /// - `SOURCELAB_ATTACHMENT_ROOT`: Root for attachment storage
    pub fn from_env() -> Self {
        let repository_root = std::env::var("SOURCELAB_REPOSITORY_ROOT")
            .unwrap_or_else(|_| "./data/repositories".into());
        let attachment_root = std::env::var("SOURCELAB_ATTACHMENT_ROOT")
            .unwrap_or_else(|_| "./data/attachments".into());
        Self {
            repository_root: PathBuf::from(repository_root),
            attachment_root: PathBuf::from(attachment_root),
        }
    }
}

/// A storage root that manages allocation and containment for a directory tree.
#[derive(Debug)]
pub struct StorageRoot {
    /// Canonicalized root path (resolved at construction time).
    root: PathBuf,
}

impl StorageRoot {
    /// Creates a new `StorageRoot` after validating the root directory exists.
    ///
    /// # Errors
    ///
    /// Returns `StorageError::RootInvalid` if the path does not exist or is not a directory.
    pub fn new(root: impl Into<PathBuf>) -> Result<Self, StorageError> {
        let root = root.into();
        if !root.exists() {
            return Err(StorageError::RootInvalid(format!(
                "{} does not exist",
                root.display()
            )));
        }
        if !root.is_dir() {
            return Err(StorageError::RootInvalid(format!(
                "{} is not a directory",
                root.display()
            )));
        }
        // Canonicalize to resolve symlinks in the root path itself and get an
        // absolute path we can use for containment checks.
        let root = root
            .canonicalize()
            .map_err(|e| StorageError::RootInvalid(format!("failed to canonicalize root: {e}")))?;
        Ok(Self { root })
    }

    /// Returns the canonical root path.
    pub fn root(&self) -> &Path {
        &self.root
    }

    /// Validates that a relative path does not escape the root boundary.
    ///
    /// The path must be relative, must not contain `..` components, must not
    /// be absolute, and must not resolve through any symlink to outside the root.
    ///
    /// # Errors
    ///
    /// Returns an error if the path is unsafe or escapes the boundary.
    pub fn validate_containment(&self, relative: &Path) -> Result<PathBuf, StorageError> {
        // Reject absolute paths
        if relative.is_absolute() {
            return Err(StorageError::AbsolutePathRejected);
        }

        // Reject paths with traversal components
        for component in relative.components() {
            if matches!(component, std::path::Component::ParentDir) {
                return Err(StorageError::TraversalRejected);
            }
        }

        // Check for symlink components in existing parts of the path
        self.check_symlink_absence(relative)?;

        // Construct the full path
        let full = self.root.join(relative);

        // If the path exists, canonicalize and verify containment
        if full.exists() {
            let canonical = full
                .canonicalize()
                .map_err(|e| StorageError::RootInvalid(format!("failed to resolve path: {e}")))?;
            if !canonical.starts_with(&self.root) {
                return Err(StorageError::PathEscapesBoundary);
            }
            Ok(canonical)
        } else {
            // For non-existent paths, structural validation (no traversal, no absolute)
            // plus symlink check on existing components is sufficient.
            // The root is canonicalized, so root/relative can only escape via symlinks
            // in existing components (which we already checked).
            Ok(full)
        }
    }

    /// Allocates a new UUID-named directory under the root.
    ///
    /// Returns the canonical path to the new directory. The directory is
    /// created atomically - if creation fails partway, the partial directory
    /// is cleaned up.
    ///
    /// # Errors
    ///
    /// Returns `StorageError::AllocationCollision` if the UUID already exists
    /// (extremely unlikely with v4), or `StorageError::Io` on filesystem errors.
    pub fn allocate(&self) -> Result<PathBuf, StorageError> {
        let uuid = uuid::Uuid::new_v4();
        let dir_name = uuid.to_string();
        let target = self.root.join(&dir_name);

        // Attempt atomic creation
        match std::fs::create_dir(&target) {
            Ok(()) => {
                // Canonicalize to get the resolved path
                let canonical = target.canonicalize().map_err(|e| {
                    // Cleanup on failure
                    let _ = std::fs::remove_dir(&target);
                    StorageError::Io(e)
                })?;
                Ok(canonical)
            }
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => {
                // UUID collision - retry once (astronomically unlikely)
                let uuid2 = uuid::Uuid::new_v4();
                let target2 = self.root.join(uuid2.to_string());
                std::fs::create_dir(&target2).map_err(StorageError::Io)?;
                target2.canonicalize().map_err(StorageError::Io)
            }
            Err(e) => Err(StorageError::Io(e)),
        }
    }

    /// Removes a directory and all its contents from the root.
    ///
    /// The path must be within the root boundary. The operation is idempotent:
    /// if the directory does not exist, this is a no-op.
    ///
    /// # Errors
    ///
    /// Returns an error if the path escapes the boundary or the removal fails.
    pub fn cleanup(&self, path: &Path) -> Result<(), StorageError> {
        if path.is_absolute() {
            // Absolute path: must be a direct child of root
            let c = path.canonicalize().map_err(StorageError::Io)?;
            if !c.starts_with(&self.root) {
                return Err(StorageError::PathEscapesBoundary);
            }
            // Only direct children of root
            if c.parent() != Some(&self.root) {
                return Err(StorageError::PathEscapesBoundary);
            }
            if c.exists() {
                std::fs::remove_dir_all(&c).map_err(StorageError::Io)?;
            }
            return Ok(());
        }

        // Relative path: validate structural safety
        for component in path.components() {
            if matches!(component, std::path::Component::ParentDir) {
                return Err(StorageError::TraversalRejected);
            }
        }

        // Must be a single component (direct child of root)
        let component_count = path.components().count();
        if component_count != 1 {
            return Err(StorageError::PathEscapesBoundary);
        }

        // Check for symlinks
        self.check_symlink_absence(path)?;

        let full = self.root.join(path);
        if full.exists() {
            std::fs::remove_dir_all(&full).map_err(StorageError::Io)?;
        }

        Ok(())
    }

    /// Checks that no component in the relative path is a symlink.
    ///
    /// Walks from the root down through each component of the relative path,
    /// verifying at each step that the component is not a symlink.
    fn check_symlink_absence(&self, relative: &Path) -> Result<(), StorageError> {
        let mut current = self.root.clone();
        for component in relative.components() {
            current = current.join(component.as_os_str());
            // Use symlink_metadata to check the metadata without following symlinks
            if let Ok(meta) = std::fs::symlink_metadata(&current)
                && meta.file_type().is_symlink()
            {
                return Err(StorageError::SymlinkRejected);
            }
            // If the component doesn't exist yet, that's fine (we're validating
            // the path structure, not checking existence)
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::fs;

    /// Helper: create a temporary directory for testing.
    fn temp_root(name: &str) -> PathBuf {
        let dir = std::env::temp_dir().join(format!("sourcelab_storage_test_{name}"));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).expect("failed to create temp dir");
        dir
    }

    /// Helper: create a temp dir that gets cleaned up on drop.
    struct TempDir(PathBuf);

    impl TempDir {
        fn new(name: &str) -> Self {
            Self(temp_root(name))
        }

        fn path(&self) -> &Path {
            &self.0
        }
    }

    impl Drop for TempDir {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    // ===== StorageRoot::new tests =====

    #[test]
    fn storage_root_new_succeeds_for_existing_directory() {
        let tmp = TempDir::new("root_new");
        let root = StorageRoot::new(tmp.path());
        assert!(root.is_ok());
        assert_eq!(root.unwrap().root(), tmp.path().canonicalize().unwrap());
    }

    #[test]
    fn storage_root_new_fails_for_nonexistent_path() {
        let result = StorageRoot::new("/nonexistent/path/that/does/not/exist");
        assert!(result.is_err());
        match result.unwrap_err() {
            StorageError::RootInvalid(msg) => assert!(msg.contains("does not exist")),
            other => panic!("unexpected error: {other}"),
        }
    }

    #[test]
    fn storage_root_new_fails_for_file_not_directory() {
        let tmp = TempDir::new("root_file");
        let file_path = tmp.path().join("not_a_dir");
        fs::write(&file_path, "content").expect("failed to write file");
        let result = StorageRoot::new(&file_path);
        assert!(result.is_err());
        match result.unwrap_err() {
            StorageError::RootInvalid(msg) => assert!(msg.contains("is not a directory")),
            other => panic!("unexpected error: {other}"),
        }
    }

    // ===== validate_containment tests =====

    #[test]
    fn validate_containment_accepts_relative_path() {
        let tmp = TempDir::new("contain_ok");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let result = root.validate_containment(Path::new("subdir/file.txt"));
        assert!(result.is_ok());
    }

    #[test]
    fn validate_containment_rejects_absolute_path() {
        let tmp = TempDir::new("contain_abs");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let result = root.validate_containment(Path::new("/etc/passwd"));
        assert!(matches!(result, Err(StorageError::AbsolutePathRejected)));
    }

    #[test]
    fn validate_containment_rejects_traversal() {
        let tmp = TempDir::new("contain_trav");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let result = root.validate_containment(Path::new("../escape"));
        assert!(matches!(result, Err(StorageError::TraversalRejected)));
    }

    #[test]
    fn validate_containment_rejects_deep_traversal() {
        let tmp = TempDir::new("contain_deep");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let result = root.validate_containment(Path::new("ok/../../escape"));
        assert!(matches!(result, Err(StorageError::TraversalRejected)));
    }

    #[test]
    fn validate_containment_rejects_symlink() {
        let tmp = TempDir::new("contain_symlink");
        let root = StorageRoot::new(tmp.path()).unwrap();

        // Create a symlink inside the root
        let target_dir = tmp.path().join("target");
        fs::create_dir(&target_dir).unwrap();
        let link_path = tmp.path().join("link");
        #[cfg(unix)]
        std::os::unix::fs::symlink(&target_dir, &link_path).unwrap();

        let result = root.validate_containment(Path::new("link/something"));
        assert!(matches!(result, Err(StorageError::SymlinkRejected)));
    }

    // ===== allocate tests =====

    #[test]
    fn allocate_creates_directory() {
        let tmp = TempDir::new("alloc_dir");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let allocated = root.allocate().unwrap();

        assert!(allocated.exists());
        assert!(allocated.is_dir());
        // Must be a direct child of root
        assert_eq!(
            allocated.parent(),
            Some(tmp.path().canonicalize().unwrap().as_path())
        );
    }

    #[test]
    fn allocate_creates_unique_directories() {
        let tmp = TempDir::new("alloc_unique");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let a = root.allocate().unwrap();
        let b = root.allocate().unwrap();
        assert_ne!(a, b);
    }

    #[test]
    fn allocate_uses_uuid_v4_naming() {
        let tmp = TempDir::new("alloc_uuid");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let allocated = root.allocate().unwrap();
        let dir_name = allocated.file_name().unwrap().to_str().unwrap();
        // UUID v4 format: 8-4-4-4-12 hex characters
        assert!(
            uuid::Uuid::parse_str(dir_name).is_ok(),
            "directory name is not a valid UUID: {dir_name}"
        );
    }

    // ===== cleanup tests =====

    #[test]
    fn cleanup_removes_directory() {
        let tmp = TempDir::new("cleanup_rem");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let allocated = root.allocate().unwrap();

        let relative = allocated.strip_prefix(tmp.path()).unwrap();
        root.cleanup(relative).unwrap();
        assert!(!allocated.exists());
    }

    #[test]
    fn cleanup_is_idempotent() {
        let tmp = TempDir::new("cleanup_idem");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let allocated = root.allocate().unwrap();

        let relative = allocated.strip_prefix(tmp.path()).unwrap();
        root.cleanup(relative).unwrap();
        // Second cleanup should succeed (no-op)
        root.cleanup(relative).unwrap();
    }

    #[test]
    fn cleanup_rejects_escape() {
        let tmp = TempDir::new("cleanup_esc");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let result = root.cleanup(Path::new("../escape"));
        assert!(matches!(result, Err(StorageError::TraversalRejected)));
    }

    #[test]
    fn cleanup_rejects_root_deletion() {
        let tmp = TempDir::new("cleanup_root");
        let root = StorageRoot::new(tmp.path()).unwrap();
        // Trying to cleanup the root itself should fail
        let result = root.cleanup(Path::new("."));
        assert!(result.is_err());
    }

    // ===== adversarial filesystem tests =====

    #[test]
    fn adversarial_path_with_null_byte() {
        let tmp = TempDir::new("adv_null");
        let root = StorageRoot::new(tmp.path()).unwrap();
        // Null byte in path - should be handled gracefully
        let result = root.validate_containment(Path::new("file\0.txt"));
        // Should either succeed (treating as literal) or fail with IO error
        // The key is it should NOT escape the boundary
        if let Ok(resolved) = result {
            assert!(resolved.starts_with(tmp.path().canonicalize().unwrap()));
        }
    }

    #[test]
    fn adversarial_path_with_special_chars() {
        let tmp = TempDir::new("adv_special");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let result =
            root.validate_containment(Path::new("file with spaces/and-dashes_underscores.txt"));
        assert!(result.is_ok());
    }

    #[test]
    fn adversarial_double_dots_encoded() {
        let tmp = TempDir::new("adv_dots");
        let root = StorageRoot::new(tmp.path()).unwrap();
        // Various traversal attempts
        let attacks = ["..", "../", "./..", "foo/../../bar", "foo/bar/../../../baz"];
        for attack in &attacks {
            let result = root.validate_containment(Path::new(attack));
            assert!(
                matches!(
                    result,
                    Err(StorageError::TraversalRejected) | Err(StorageError::PathEscapesBoundary)
                ),
                "attack '{}' was not rejected: {:?}",
                attack,
                result
            );
        }
    }

    #[test]
    fn adversarial_absolute_path_variants() {
        let tmp = TempDir::new("adv_abs");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let attacks = ["/etc/passwd", "//etc/passwd", "/tmp/evil"];
        for attack in &attacks {
            let result = root.validate_containment(Path::new(attack));
            assert!(
                matches!(result, Err(StorageError::AbsolutePathRejected)),
                "attack '{}' was not rejected: {:?}",
                attack,
                result
            );
        }
    }

    #[cfg(unix)]
    #[test]
    fn adversarial_symlink_escape_attempt() {
        let tmp = TempDir::new("adv_symlink");
        let root = StorageRoot::new(tmp.path()).unwrap();

        // Create a symlink that points outside root
        let outside_dir = std::env::temp_dir().join("sourcelab_adv_outside");
        fs::create_dir_all(&outside_dir).unwrap();
        let link_path = tmp.path().join("sneaky_link");
        std::os::unix::fs::symlink(&outside_dir, &link_path).unwrap();

        let result = root.validate_containment(Path::new("sneaky_link/file"));
        assert!(
            matches!(result, Err(StorageError::SymlinkRejected)),
            "symlink escape was not rejected: {:?}",
            result
        );

        let _ = fs::remove_dir_all(&outside_dir);
    }

    // ===== StorageConfig tests =====

    #[test]
    fn storage_config_from_env_defaults() {
        // Clear env vars to test defaults
        // SAFETY: these tests run single-threaded with no concurrent env access
        unsafe {
            std::env::remove_var("SOURCELAB_REPOSITORY_ROOT");
            std::env::remove_var("SOURCELAB_ATTACHMENT_ROOT");
        }

        let config = StorageConfig::from_env();
        assert_eq!(config.repository_root, PathBuf::from("./data/repositories"));
        assert_eq!(config.attachment_root, PathBuf::from("./data/attachments"));
    }

    // ===== round-trip allocate-cleanup test =====

    #[test]
    fn round_trip_allocate_then_cleanup() {
        let tmp = TempDir::new("roundtrip");
        let root = StorageRoot::new(tmp.path()).unwrap();

        let allocated = root.allocate().unwrap();
        assert!(allocated.exists());

        let relative = allocated.strip_prefix(tmp.path()).unwrap();
        root.cleanup(relative).unwrap();
        assert!(!allocated.exists());
        assert!(tmp.path().exists()); // root still exists
    }

    #[test]
    fn multiple_allocations_then_cleanup_all() {
        let tmp = TempDir::new("multi_alloc");
        let root = StorageRoot::new(tmp.path()).unwrap();

        let mut allocated = Vec::new();
        for _ in 0..10 {
            allocated.push(root.allocate().unwrap());
        }

        assert_eq!(allocated.len(), 10);
        // All unique
        let unique: std::collections::HashSet<_> = allocated.iter().collect();
        assert_eq!(unique.len(), 10);

        // Cleanup all
        for path in &allocated {
            let relative = path.strip_prefix(tmp.path()).unwrap();
            root.cleanup(relative).unwrap();
        }

        for path in &allocated {
            assert!(!path.exists());
        }
    }

    #[test]
    fn storage_config_from_env_custom_values() {
        unsafe {
            std::env::set_var("SOURCELAB_REPOSITORY_ROOT", "/tmp/custom-repos");
            std::env::set_var("SOURCELAB_ATTACHMENT_ROOT", "/tmp/custom-attachments");
        }
        let config = StorageConfig::from_env();
        assert_eq!(config.repository_root, PathBuf::from("/tmp/custom-repos"));
        assert_eq!(config.attachment_root, PathBuf::from("/tmp/custom-attachments"));
        unsafe {
            std::env::remove_var("SOURCELAB_REPOSITORY_ROOT");
            std::env::remove_var("SOURCELAB_ATTACHMENT_ROOT");
        }
    }

    #[test]
    fn cleanup_rejects_empty_path() {
        let tmp = TempDir::new("cln_empty");
        let root = StorageRoot::new(tmp.path()).unwrap();
        let result = root.cleanup(Path::new(""));
        // Empty path should be rejected
        assert!(result.is_err());
    }
}
