// Package accountnamespace centralizes former username link resolution.
package accountnamespace

import "strings"

func AliasKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// UsernameOrAliasSQL is for web links and authenticated native directory
// lookups, never login. Qualifier must be a fixed SQL table/alias, not input.
func UsernameOrAliasSQL(qualifier string) string {
	return "(" + qualifier + ".username = ? OR EXISTS (SELECT 1 FROM username_aliases ua WHERE ua.name_key = ? AND ua.user_id = " + qualifier + ".id))"
}
