// Package worksearch shares literal search semantics between repository work lists.
package worksearch

import "strings"

// MaxBytes bounds the user-supplied text before building a LIKE pattern.
const MaxBytes = 256

var escape = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

// Pattern returns a bound parameter for LOWER(column) LIKE ? ESCAPE '!'.
// Only the surrounding wildcards have SQL meaning.
func Pattern(text string) string {
	return "%" + escape.Replace(strings.ToLower(text)) + "%"
}
