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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_full_version() {
        let v = LoreVersionInfo::parse("lore 0.8.5+312").unwrap();
        assert_eq!(v.full_version, "lore 0.8.5+312");
        assert_eq!(v.major, 0);
        assert_eq!(v.minor, 8);
        assert_eq!(v.patch, 5);
        assert_eq!(v.build, Some(312));
    }

    #[test]
    fn parse_minimal_version() {
        let v = LoreVersionInfo::parse("0.8.5").unwrap();
        assert_eq!(v.major, 0);
        assert_eq!(v.minor, 8);
        assert_eq!(v.patch, 5);
        assert_eq!(v.build, None);
    }

    #[test]
    fn parse_with_build_number() {
        let v = LoreVersionInfo::parse("1.2.3+456").unwrap();
        assert_eq!(v.major, 1);
        assert_eq!(v.minor, 2);
        assert_eq!(v.patch, 3);
        assert_eq!(v.build, Some(456));
    }

    #[test]
    fn parse_no_prefix() {
        let v = LoreVersionInfo::parse("1.2.3").unwrap();
        assert!(!v.full_version.starts_with("lore "));
        assert_eq!(v.major, 1);
        assert_eq!(v.minor, 2);
        assert_eq!(v.patch, 3);
        assert_eq!(v.build, None);
    }

    #[test]
    fn parse_0_0_0() {
        let v = LoreVersionInfo::parse("0.0.0").unwrap();
        assert_eq!(v.major, 0);
        assert_eq!(v.minor, 0);
        assert_eq!(v.patch, 0);
    }

    #[test]
    fn parse_major_minor_only() {
        let v = LoreVersionInfo::parse("1.2").unwrap();
        assert_eq!(v.major, 1);
        assert_eq!(v.minor, 2);
        assert_eq!(v.patch, 0);
    }

    #[test]
    fn parse_invalid_empty_string() {
        assert!(LoreVersionInfo::parse("").is_err());
    }

    #[test]
    fn parse_invalid_garbage() {
        assert!(LoreVersionInfo::parse("not-a-version").is_err());
    }

    #[test]
    fn parse_invalid_no_dot() {
        assert!(LoreVersionInfo::parse("123").is_err());
    }

    #[test]
    fn parse_very_long_invalid_string() {
        // Very long but structurally invalid version
        let long = "lore ".to_string() + &"a.".repeat(100) + "b";
        assert!(LoreVersionInfo::parse(&long).is_err());
    }

    #[test]
    fn is_compatible_equal() {
        let v = LoreVersionInfo::parse("0.8.5").unwrap();
        assert!(v.is_compatible("0.8.5"));
    }

    #[test]
    fn is_compatible_newer() {
        let v = LoreVersionInfo::parse("0.9.0").unwrap();
        assert!(v.is_compatible("0.8.5"));
    }

    #[test]
    fn is_compatible_older() {
        let v = LoreVersionInfo::parse("0.8.4").unwrap();
        assert!(!v.is_compatible("0.8.5"));
    }

    #[test]
    fn is_compatible_invalid_minimum() {
        let v = LoreVersionInfo::parse("0.8.5").unwrap();
        assert!(!v.is_compatible("not-a-version"));
    }

    #[test]
    fn parse_version_with_leading_newline() {
        let v = LoreVersionInfo::parse("\nlore 0.8.5+312\n").unwrap();
        assert_eq!(v.major, 0);
        assert_eq!(v.build, Some(312));
    }

    #[test]
    fn parse_version_with_trailing_spaces() {
        let v = LoreVersionInfo::parse("  lore 0.8.5+312  ").unwrap();
        assert_eq!(v.major, 0);
    }

    #[test]
    fn parse_invalid_build_number() {
        assert!(LoreVersionInfo::parse("0.8.5+abc").is_err());
    }

    #[test]
    fn parse_invalid_major() {
        assert!(LoreVersionInfo::parse("abc.8.5").is_err());
    }

    #[test]
    fn parse_version_with_extra_parts() {
        let v = LoreVersionInfo::parse("0.8.5.extra").unwrap();
        assert_eq!(v.major, 0);
        assert_eq!(v.minor, 8);
        assert_eq!(v.patch, 5);
    }

    #[test]
    fn is_compatible_major_version_difference() {
        let v = LoreVersionInfo::parse("1.0.0").unwrap();
        assert!(v.is_compatible("0.8.5"));
        assert!(!v.is_compatible("2.0.0"));
    }

    #[test]
    fn is_compatible_empty_string() {
        let v = LoreVersionInfo::parse("0.8.5").unwrap();
        assert!(!v.is_compatible(""));
    }
}
