package authapi

import "errors"

// loreScopeSet is the canonical, persisted Lore token capability set. Write
// capability implies read capability, matching the previous Rust implementation.
type loreScopeSet struct {
	hasWrite bool
}

// parseLoreScopeSet accepts only the two canonical persisted spellings. Any
// user-supplied ordering or extra scope is rejected rather than normalized.
func parseLoreScopeSet(value string) (loreScopeSet, error) {
	switch value {
	case "lore:read":
		return loreScopeSet{}, nil
	case "lore:read lore:write":
		return loreScopeSet{hasWrite: true}, nil
	default:
		return loreScopeSet{}, errors.New("invalid Lore token scopes")
	}
}

// String returns the canonical space-delimited claim representation.
func (s loreScopeSet) String() string {
	if s.hasWrite {
		return "lore:read lore:write"
	}
	return "lore:read"
}

// contains reports whether the set grants scope.
func (s loreScopeSet) contains(scope string) bool {
	switch scope {
	case "lore:read":
		return true
	case "lore:write":
		return s.hasWrite
	default:
		return false
	}
}
