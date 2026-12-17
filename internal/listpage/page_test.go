package listpage

import (
	"math"
	"net/url"
	"strconv"
	"testing"
)

func TestNumberedPagingBoundsAndEmptyResult(t *testing.T) {
	for _, test := range []struct {
		query  string
		want   Request
		offset int
	}{
		{want: Request{1, 20}},
		{"page=2", Request{2, 20}, 20},
		{"page=3&per_page=12", Request{3, 12}, 24},
		{"page=0&per_page=0", Request{1, 1}, 0},
		{"page=1&per_page=101", Request{1, 100}, 0},
	} {
		q, _ := url.ParseQuery(test.query)
		got, err := Parse(q, 20)
		if err != nil || got != test.want || got.Offset() != test.offset {
			t.Errorf("query %q: got %#v, %v / want %#v", test.query, got, err, test.want)
		}
	}
	for _, raw := range []string{"page=-2", "page=2.1", "per_page=abc", "page=" + strconv.Itoa(math.MaxInt) + "&per_page=100"} {
		q, _ := url.ParseQuery(raw)
		if _, err := Parse(q, 20); err == nil {
			t.Errorf("accepted malformed paging query %q", raw)
		}
	}
	if got := NewResult[string](nil, 0, Request{1, 20}); got.Items == nil || got.TotalPages != 0 {
		t.Errorf("empty page: %+v", got)
	}
	if got := NewResult([]string{"a"}, 101, Request{6, 20}); got.TotalPages != 6 || got.PerPage != 20 || got.Page != 6 {
		t.Errorf("last page: %+v", got)
	}
}
