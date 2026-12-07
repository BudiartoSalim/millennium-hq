 1	package httpapi
 2
 3	import (
 4		"errors"
 5		"net/http"
 6
 7		"example.com/pollbox/internal/domain"
 8	)
 9
10	// status maps an error from the use cases to an HTTP status.
11	func status(err error) int {
12		switch {
13		case errors.Is(err, domain.ErrNoSuchOption):
14			return http.StatusBadRequest
15		default:
16			return http.StatusInternalServerError
17		}
18	}
