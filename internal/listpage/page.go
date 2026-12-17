// Package listpage defines the numbered page contract shared by repository work lists.
package listpage

import (
	"fmt"
	"math"
	"net/url"
	"strconv"
)

const MaxSize = 100

type Request struct {
	Number int
	Size   int
}

func Parse(values url.Values, defaultSize int) (Request, error) {
	read := func(key string, fallback int) (int, error) {
		if raw := values.Get(key); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || value < 0 {
				return 0, fmt.Errorf("invalid %s", key)
			}
			return value, nil
		}
		return fallback, nil
	}
	number, err := read("page", 1)
	if err != nil {
		return Request{}, err
	}
	size, err := read("per_page", defaultSize)
	if err != nil {
		return Request{}, err
	}
	p := Request{Number: max(1, number), Size: max(1, min(MaxSize, size))}
	if p.Number-1 > math.MaxInt/p.Size {
		return Request{}, fmt.Errorf("invalid page")
	}
	return p, nil
}

func (p Request) Offset() int { return (p.Number - 1) * p.Size }

type Result[T any] struct {
	Items      []T `json:"items"`
	Total      int `json:"total"`
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalPages int `json:"total_pages"`
}

func NewResult[T any](items []T, total int, p Request) Result[T] {
	if items == nil {
		items = []T{}
	}
	pages := 0
	if total > 0 {
		pages = 1 + (total-1)/p.Size
	}
	return Result[T]{Items: items, Total: total, Page: p.Number, PerPage: p.Size, TotalPages: pages}
}
