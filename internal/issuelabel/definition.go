// Package issuelabel shares the input contract for labels and label templates.
package issuelabel

import (
	"errors"
	"regexp"
	"strings"
)

type Definition struct {
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Normalize returns the representation stored in a repository or catalogue.
func (d Definition) Normalize() (Definition, error) {
	d.Name = strings.TrimSpace(d.Name)
	if len(d.Name) == 0 || len(d.Name) > 64 {
		return Definition{}, errors.New("label name must be between 1 and 64 characters")
	}
	if !colorPattern.MatchString(d.Color) {
		return Definition{}, errors.New("label color must be a #RRGGBB value")
	}
	if len(d.Description) > 255 {
		return Definition{}, errors.New("label description is too long")
	}
	return d, nil
}

func NormalizeColor(color string) string { return strings.ToLower(color) }
