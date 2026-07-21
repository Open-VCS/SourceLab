//! Lore version compatibility checking.

use crate::error::LoreAdapterError;

/// Information about the linked Lore version.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LoreVersionInfo {
    /// The library version string (e.g., "0.8.6-nightly").
    pub library_version: String,
    /// The interface version string (e.g., "0.8.6-nightly").
    pub interface_version: String,
    /// The minimum version required by this adapter.
    pub minimum_version: String,
}

impl LoreVersionInfo {
    /// Returns the linked Lore library version.
    #[must_use]
    pub fn library_version() -> String {
        lore::LORE_LIBRARY_VERSION.to_string()
    }

    /// Returns the current version info.
    #[must_use]
    pub fn current() -> Self {
        Self {
            library_version: Self::library_version(),
            interface_version: Self::library_version(), // In Lore, these are the same
            minimum_version: "0.8.5".to_string(), // Minimum version we support
        }
    }

    /// Checks if the linked Lore version is compatible with this adapter.
    ///
    /// Returns `Ok(())` if compatible, or `Err(LoreAdapterError::VersionIncompatibility)` if not.
    pub fn check_compatibility(&self) -> Result<(), LoreAdapterError> {
        // Parse the major.minor version from the library version
        let lib_version = self.parse_version(&self.library_version)?;
        let min_version = self.parse_version(&self.minimum_version)?;

        if lib_version < min_version {
            return Err(LoreAdapterError::VersionIncompatibility(format!(
                "Lore library version {} is below minimum required {}",
                self.library_version, self.minimum_version
            )));
        }

        Ok(())
    }

    /// Parses a version string like "0.8.6-nightly" into (major, minor, patch).
    fn parse_version(&self, version_str: &str) -> Result<(u32, u32, u32), LoreAdapterError> {
        // Strip any pre-release suffix (e.g., "-nightly")
        let base_version = version_str
            .split('-')
            .next()
            .unwrap_or(version_str);

        let parts: Vec<&str> = base_version.split('.').collect();
        if parts.len() < 2 {
            return Err(LoreAdapterError::VersionIncompatibility(format!(
                "Invalid version format: {version_str}"
            )));
        }

        let major = parts[0]
            .parse::<u32>()
            .map_err(|e| LoreAdapterError::VersionIncompatibility(format!("Invalid major version: {e}")))?;
        let minor = parts[1]
            .parse::<u32>()
            .map_err(|e| LoreAdapterError::VersionIncompatibility(format!("Invalid minor version: {e}")))?;
        let patch = if parts.len() > 2 {
            parts[2]
                .parse::<u32>()
                .unwrap_or(0)
        } else {
            0
        };

        Ok((major, minor, patch))
    }
}

impl Default for LoreVersionInfo {
    fn default() -> Self {
        Self::current()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_version_info_creation() {
        let info = LoreVersionInfo::current();
        assert!(!info.library_version.is_empty());
        assert!(!info.interface_version.is_empty());
        assert!(!info.minimum_version.is_empty());
    }

    #[test]
    fn test_version_compatibility_check() {
        let info = LoreVersionInfo::current();
        assert!(info.check_compatibility().is_ok());
    }

    #[test]
    fn test_version_parsing() {
        let info = LoreVersionInfo::current();

        // Test valid versions
        assert_eq!(info.parse_version("0.8.5"), Ok((0, 8, 5)));
        assert_eq!(info.parse_version("0.8.6-nightly"), Ok((0, 8, 6)));
        assert_eq!(info.parse_version("1.0.0"), Ok((1, 0, 0)));
        assert_eq!(info.parse_version("2.3"), Ok((2, 3, 0)));

        // Test invalid version
        assert!(info.parse_version("invalid").is_err());
    }

    #[test]
    fn test_minimum_version_check() {
        let info = LoreVersionInfo {
            library_version: "0.8.5".to_string(),
            interface_version: "0.8.5".to_string(),
            minimum_version: "0.8.5".to_string(),
        };
        assert!(info.check_compatibility().is_ok());

        let info_below_min = LoreVersionInfo {
            library_version: "0.8.4".to_string(),
            interface_version: "0.8.4".to_string(),
            minimum_version: "0.8.5".to_string(),
        };
        assert!(info_below_min.check_compatibility().is_err());
    }
}
