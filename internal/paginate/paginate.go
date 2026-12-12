// Package paginate holds the offset pagination shaping shared by listing APIs.
package paginate

// Trim caps items at pageSize and reports the next offset when another page
// exists and stays within maxOffset.
func Trim[T any](items []T, offset, pageSize, maxOffset int) ([]T, *int) {
	if len(items) <= pageSize {
		return items, nil
	}
	items = items[:pageSize]
	if next := offset + pageSize; next <= maxOffset {
		return items, &next
	}
	return items, nil
}
