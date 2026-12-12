package workqueue

import "testing"

// TestReviewPageCapsNextOffset guards the shared paginate.Trim cap: a page that
// claims more items must never advertise an offset beyond maxOffset.
func TestReviewPageCapsNextOffset(t *testing.T) {
	full := make([]int, pageSize+1)
	for i := range full {
		full[i] = i
	}

	items, next := reviewPage(full, 0)
	if len(items) != pageSize || next == nil || *next != pageSize {
		t.Fatalf("first page = %d items, next %v; want %d and %d", len(items), next, pageSize, pageSize)
	}

	if items, next := reviewPage(full[:pageSize], 0); len(items) != pageSize || next != nil {
		t.Fatalf("short page = %d items, next %v; want %d and nil", len(items), next, pageSize)
	}

	limit := maxOffset - pageSize
	if _, next := reviewPage(full, limit); next == nil || *next != maxOffset {
		t.Fatalf("page at limit next = %v; want %d", next, maxOffset)
	}

	items, next = reviewPage(full, maxOffset)
	if len(items) != pageSize || next != nil {
		t.Fatalf("page at max offset = %d items, next %v; want %d and nil", len(items), next, pageSize)
	}
}
