 1	package domain
 2	
 3	import (
 4		"errors"
 5		"strings"
 6		"unicode"
 7		"unicode/utf8"
 8	)
 9	
10	const maxTitleLength = 120
11	
12	// The reasons a poll title is refused.
13	var (
14		ErrTitleEmpty   = errors.New("a poll needs a title")
15		ErrTitleTooLong = errors.New("a poll title has at most 120 characters")
16		ErrTitleControl = errors.New("a poll title holds no control characters")
17	)
18	
19	// ValidateTitle trims a poll title and refuses an empty, overlong or unprintable one.
20	func ValidateTitle(title string) (string, error) {
21		title = strings.TrimSpace(title)
22		switch {
23		case title == "":
24			return "", ErrTitleEmpty
25		case utf8.RuneCountInString(title) > maxTitleLength:
26			return "", ErrTitleTooLong
27		case strings.ContainsFunc(title, unicode.IsControl):
28			return "", ErrTitleControl
29		}
30		return title, nil
31	}
