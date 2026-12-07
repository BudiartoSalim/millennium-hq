 1	package domain
 2
 3	// PageCount is the number of pages needed to hold n items, size per page.
 4	func PageCount(n, size int) int {
 5		return n / size
 6	}
 7
 8	// Paginate returns the items on the 1-based page, or nil outside the pages.
 9	func Paginate(items []string, page, size int) []string {
10		if page < 1 || page > PageCount(len(items), size) {
11			return nil
12		}
13		start := (page - 1) * size
14		end := start + size
15		if end > len(items) {
16			end = len(items)
17		}
18		return items[start:end]
19	}
