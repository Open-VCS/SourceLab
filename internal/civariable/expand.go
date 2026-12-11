package civariable

import (
	"fmt"
	"sort"
	"strings"
)

// Resolve verifies the entire graph before emitting values. Unprotected
// checkout still validates references against protected definitions, but
// never receives the protected values, even through expansion.
func Resolve(definitions []Definition, protectedRef bool) ([]Payload, error) {
	if len(definitions) > MaxVariables {
		return nil, fmt.Errorf("%w: a repository may have up to %d variables", ErrInvalid, MaxVariables)
	}
	byKey := make(map[string]Definition, len(definitions))
	keys := make([]string, 0, len(definitions))
	for _, d := range definitions {
		if err := d.Validate(); err != nil {
			return nil, err
		}
		if _, exists := byKey[d.Key]; exists {
			return nil, fmt.Errorf("%w: duplicate key %s", ErrInvalid, d.Key)
		}
		byKey[d.Key] = d
		keys = append(keys, d.Key)
	}
	sort.Strings(keys)

	resolved := make(map[string]string, len(definitions))
	visiting := make(map[string]bool, len(definitions))
	var walk func(string) (string, error)
	walk = func(key string) (string, error) {
		if v, ok := resolved[key]; ok {
			return v, nil
		}
		if visiting[key] {
			return "", fmt.Errorf("%w: cyclic expansion involving %s", ErrInvalid, key)
		}
		visiting[key] = true
		d := byKey[key]
		value := d.Value
		if d.Expand {
			var err error
			value, err = expand(value, func(reference string) (string, error) {
				dependency, present := byKey[reference]
				if !present {
					return "", fmt.Errorf("%w: %s references an undefined variable", ErrInvalid, key)
				}
				if dependency.Kind == KindFile {
					return "", fmt.Errorf("%w: %s cannot expand an executor-local file path", ErrInvalid, key)
				}
				if dependency.Protected && !d.Protected {
					return "", fmt.Errorf("%w: %s must be protected to reference a protected value", ErrInvalid, key)
				}
				if visibilityRank(d.Visibility) < visibilityRank(dependency.Visibility) {
					return "", fmt.Errorf("%w: %s cannot reference a more restricted value", ErrInvalid, key)
				}
				return walk(reference)
			})
			if err != nil {
				return "", err
			}
		}
		if d.Visibility != Visible {
			if err := validateMaskedValue(value); err != nil {
				return "", err
			}
		}
		delete(visiting, key)
		resolved[key] = value
		return value, nil
	}

	var total int
	var out []Payload
	for _, key := range keys {
		value, err := walk(key)
		if err != nil {
			return nil, err
		}
		d := byKey[key]
		total += len(value) + len(key)
		if total > MaxPayload {
			return nil, fmt.Errorf("%w: combined resolved values and keys must not exceed %d KiB", ErrInvalid, MaxPayload>>10)
		}
		if !d.Protected || protectedRef {
			out = append(out, Payload{Key: key, Value: value, Kind: d.Kind, Mask: d.Visibility != Visible})
		}
	}
	return out, nil
}

func visibilityRank(visibility string) int {
	switch visibility {
	case Hidden:
		return 2
	case Masked:
		return 1
	default:
		return 0
	}
}

func referenceByte(b byte) bool {
	return ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z') || ('0' <= b && b <= '9') || b == '_'
}

// expand understands only explicit variable references and the $$ escape.
// Inserted bytes are never rescanned, interpreted as commands, or looked up
// in the server's process environment.
func expand(value string, resolve func(string) (string, error)) (string, error) {
	var out strings.Builder
	write := func(s string) error {
		if out.Len()+len(s) > MaxValue {
			return fmt.Errorf("%w: an expanded value exceeds 8 KiB", ErrInvalid)
		}
		out.WriteString(s)
		return nil
	}
	for {
		prefix, rest, found := strings.Cut(value, "$")
		if err := write(prefix); err != nil {
			return "", err
		}
		if !found {
			return out.String(), nil
		}
		if strings.HasPrefix(rest, "$") {
			if err := write("$"); err != nil {
				return "", err
			}
			value = rest[1:]
			continue
		}
		var key string
		if strings.HasPrefix(rest, "{") {
			var closed bool
			key, value, closed = strings.Cut(rest[1:], "}")
			if !closed {
				return "", fmt.Errorf("%w: an expansion is missing its closing brace", ErrInvalid)
			}
		} else {
			i := 0
			for i < len(rest) && referenceByte(rest[i]) {
				i++
			}
			key, value = rest[:i], rest[i:]
		}
		if !validName.MatchString(key) {
			return "", fmt.Errorf("%w: expand only $NAME or ${NAME}; write $$ for a literal dollar sign", ErrInvalid)
		}
		resolved, err := resolve(key)
		if err != nil {
			return "", err
		}
		if err := write(resolved); err != nil {
			return "", err
		}
	}
}
