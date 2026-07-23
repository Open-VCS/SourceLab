//! Lore version parsing and compatibility checking.

/// Parsed Lore version information.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LoreVersionInfo {
    /// The full version string (e.g. "lore 0.8.5+312").
    pub full_version: String,
    /// Major version number.
    pub major: u32,
    /// Minor version number.
    pub minor: u32,
    /// Patch version number.
    pub patch: u32,
    /// Build number, if present (e.g. 312 from "0.8.5+312").
    pub build: Option<u32>,
}

impl LoreVersionInfo {
    /// Parses a version string from `lore --version` output.
    ///
    /// Accepts formats like:
    /// - `lore 0.8.5+312`
    /// - `0.8.5`
    /// - `0.8.5+312`
    ///
    /// # Errors
    ///
    /// Returns `Err` if the version string cannot be parsed.
    pub fn parse(version_output: &str) -> Result<Self, String> {
        let trimmed = version_output.trim();

        // Strip "lore " prefix if present
        let version_str = trimmed.strip_prefix("lore ").unwrap_or(trimmed);

        // Split on '+' for build number
        let (version_part, build) = if let Some(idx) = version_str.find('+') {
            let b = version_str[idx + 1..]
                .parse::<u32>()
                .map_err(|e| format!("invalid build number: {e}"))?;
            (&version_str[..idx], Some(b))
        } else {
            (version_str, None)
        };

        let parts: Vec<&str> = version_part.split('.').collect();
        if parts.len() < 2 {
            return Err(format!(
                "invalid version format, expected at least major.minor: {version_output}"
            ));
        }

        let major = parts[0]
            .parse::<u32>()
            .map_err(|e| format!("invalid major version: {e}"))?;
        let minor = parts[1]
            .parse::<u32>()
            .map_err(|e| format!("invalid minor version: {e}"))?;
        let patch = if parts.len() > 2 {
            parts[2].parse::<u32>().unwrap_or(0)
        } else {
            0
        };

        Ok(Self {
            full_version: trimmed.to_string(),
            major,
            minor,
            patch,
            build,
        })
    }

    /// Returns true if this version is >= the minimum required version.
    #[must_use]
    pub fn is_compatible(&self, minimum: &str) -> bool {
        let min = match Self::parse(minimum) {
            Ok(v) => v,
            Err(_) => return false,
        };
        (self.major, self.minor, self.patch) >= (min.major, min.minor, min.patch)
    }
}
